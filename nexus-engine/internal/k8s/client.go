// Package k8s wraps client-go for nexus-engine pod orchestration.
// All pods are created in the nexus-challenges namespace with standard labels.
package k8s

import (
	"bytes"
	"context"
	b64 "encoding/base64"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/remotecommand"
)

const (
	labelApp            = "app"
	labelAppValue       = "nexus-challenge"
	labelSessionID      = "nexus-session-id"
	labelChallengeID    = "nexus-challenge-id"
	labelUserID         = "nexus-user-id"
	labelRole           = "nexus-role"
	annotationTTL       = "nexus.io/ttl"
	annotationCreatedAt = "nexus.io/created-at"
	podNamePrefix       = "chal-"
)

// Pod roles. A challenge pod is something participants attack; an env pod is
// something they work in (the browser AttackBox). Both are nexus sessions, so
// they share `app=nexus-challenge` and differ only by this label.
const (
	RoleChallenge = "challenge"
	RoleEnv       = "env"
)

// NormalizeRole maps an empty role to RoleChallenge and rejects anything else,
// so an unlabelled caller keeps the pre-AttackBox behaviour.
func NormalizeRole(role string) (string, error) {
	switch role {
	case "":
		return RoleChallenge, nil
	case RoleChallenge, RoleEnv:
		return role, nil
	default:
		return "", fmt.Errorf("invalid role %q: want %q or %q", role, RoleChallenge, RoleEnv)
	}
}

// ContainerSpec mirrors state.ContainerSpec — copied to avoid import cycle.
type ContainerSpec struct {
	Name           string
	Image          string
	Ports          []int
	Env            map[string]string
	Resources      *Resources
	ReadinessProbe *ReadinessProbe
}

type Resources struct {
	CPU    string
	Memory string
}

type ReadinessProbe struct {
	HTTPGet             *HTTPGetAction
	TCPSocket           *TCPSocketAction
	Exec                *ExecAction
	InitialDelaySeconds int
	PeriodSeconds       int
	TimeoutSeconds      int
	FailureThreshold    int
}

type HTTPGetAction struct {
	Path string
	Port int
}

type TCPSocketAction struct {
	Port int
}

type ExecAction struct {
	Command []string
}

// SpawnRequest contains all info needed to create a challenge pod.
type SpawnRequest struct {
	SessionID   string
	ChallengeID string
	UserID      string
	// Single-container.
	Image string
	Ports []int
	// Multi-container (if set, Image is ignored).
	Containers []ContainerSpec
	// Single-container overrides.
	Resources        *Resources
	ReadinessProbe   *ReadinessProbe
	TTLMinutes       int
	ImagePullSecrets []string
	InternetAllowed  bool
	// Role is "challenge" or "env". Empty means "challenge".
	Role string
	// KeepAlive, when true, adds a keep-alive command to the pod so it does not
	// exit as soon as its image entrypoint returns. Env pods need it: their
	// whole job is to hold a terminal open, and a pod that exits can't exec.
	KeepAlive bool
	// Volumes are mounted into every container in the pod. Single-node only:
	// nexus runs one k3s node by design, so hostPath is the whole story.
	Volumes []VolumeMount
}

// VolumeMount attaches a host directory to every container in a pod.
type VolumeMount struct {
	// Name is the k8s volume name. Derived from the index when empty.
	Name string
	// HostPath is an absolute directory on the node. Required.
	HostPath string
	// MountPath is where it appears inside the container. Required.
	MountPath string
	// ReadWrite is deliberately inverted so the zero value is read-only,
	// which is the safe default for artefact directories.
	ReadWrite bool
}

const hostPathVolumePrefix = "vol-"

// buildPodVolumes turns the request's mounts into pod volumes and the
// container-side mounts that reference them. It rejects relative paths and
// empty fields rather than letting k8s accept a pod that will never start.
func buildPodVolumes(mounts []VolumeMount) ([]corev1.Volume, []corev1.VolumeMount, error) {
	if len(mounts) == 0 {
		return nil, nil, nil
	}
	hostPathType := corev1.HostPathDirectory
	volumes := make([]corev1.Volume, 0, len(mounts))
	containerMounts := make([]corev1.VolumeMount, 0, len(mounts))

	for i, m := range mounts {
		if m.HostPath == "" || m.MountPath == "" {
			return nil, nil, fmt.Errorf("volume %d: host_path and mount_path are required", i)
		}
		hostPath := filepath.Clean(m.HostPath)
		mountPath := filepath.Clean(m.MountPath)
		if !filepath.IsAbs(hostPath) {
			return nil, nil, fmt.Errorf("volume %d: host_path %q must be absolute", i, m.HostPath)
		}
		if !filepath.IsAbs(mountPath) {
			return nil, nil, fmt.Errorf("volume %d: mount_path %q must be absolute", i, m.MountPath)
		}

		name := m.Name
		if name == "" {
			name = fmt.Sprintf("%s%d", hostPathVolumePrefix, i)
		}
		volumes = append(volumes, corev1.Volume{
			Name: name,
			VolumeSource: corev1.VolumeSource{
				HostPath: &corev1.HostPathVolumeSource{Path: hostPath, Type: &hostPathType},
			},
		})
		containerMounts = append(containerMounts, corev1.VolumeMount{
			Name:      name,
			MountPath: mountPath,
			ReadOnly:  !m.ReadWrite,
		})
	}
	return volumes, containerMounts, nil
}

// PodInfo is returned after successful pod creation.
type PodInfo struct {
	PodName string
	PodIP   string
}

// ResourceInfo describes a single k8s resource for admin/debug views.
type ResourceInfo struct {
	SessionID string `json:"session_id"`
	Type      string `json:"type"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	PodIP     string `json:"pod_ip,omitempty"`
	Role      string `json:"role,omitempty"`
	CreatedAt string `json:"created_at"`
}

// Client is the Kubernetes adapter for nexus-engine.
type Client struct {
	clientset  *kubernetes.Clientset
	restConfig *rest.Config
	namespace  string

	// execStream is ExecStream, swappable in tests.
	execStream func(ctx context.Context, sessionID, containerName string, cmd []string,
		tty bool, stdin io.Reader, stdout, stderr io.Writer,
		sizeQueue remotecommand.TerminalSizeQueue) error
}

// k8sCtx returns a context with a 30-second timeout for K8s API calls.
func k8sCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

// New creates a Client, auto-detecting in-cluster config then falling back to kubeconfig.
func New(namespace string) (*Client, error) {
	cfg, err := rest.InClusterConfig()
	if err != nil {
		kubeconfig := os.Getenv("KUBECONFIG")
		if kubeconfig == "" {
			kubeconfig = filepath.Join(os.Getenv("HOME"), ".kube", "config")
		}
		cfg, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
		if err != nil {
			return nil, fmt.Errorf("k8s config: %w", err)
		}
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("k8s clientset: %w", err)
	}

	// Ensure namespace exists.
	ctx, cancel := k8sCtx()
	defer cancel()
	if _, err := cs.CoreV1().Namespaces().Get(ctx, namespace, metav1.GetOptions{}); err != nil {
		ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name:   namespace,
			Labels: map[string]string{"managed-by": "nexus"},
		}}
		if _, err := cs.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{}); err != nil {
			return nil, fmt.Errorf("create namespace %q: %w", namespace, err)
		}
		log.Printf("created namespace %s", namespace)
	}
	client := &Client{clientset: cs, restConfig: cfg, namespace: namespace}
	client.execStream = func(ctx context.Context, sessionID, containerName string, cmd []string, tty bool, stdin io.Reader, stdout, stderr io.Writer, sizeQueue remotecommand.TerminalSizeQueue) error {
		return client.rawExecStream(ctx, sessionID, containerName, cmd, tty, stdin, stdout, stderr, sizeQueue)
	}
	return client, nil
}

// rawExecStream is the default implementation of ExecStream, kept separate so
// tests can swap Client.execStream without the REST path.
func (c *Client) rawExecStream(ctx context.Context, sessionID, containerName string, cmd []string, tty bool, stdin io.Reader, stdout, stderr io.Writer, sizeQueue remotecommand.TerminalSizeQueue) error {
	podName := podNamePrefix + sessionID
	req := c.clientset.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(podName).
		Namespace(c.namespace).
		SubResource("exec")

	opts := &corev1.PodExecOptions{
		Command: cmd,
		Stdin:   stdin != nil,
		Stdout:  stdout != nil,
		Stderr:  stderr != nil,
		TTY:     tty,
	}
	if containerName != "" {
		opts.Container = containerName
	}
	req.VersionedParams(opts, scheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(c.restConfig, "POST", req.URL())
	if err != nil {
		return fmt.Errorf("create spdy executor: %w", err)
	}

	return executor.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin:             stdin,
		Stdout:            stdout,
		Stderr:            stderr,
		Tty:               tty,
		TerminalSizeQueue: sizeQueue,
	})
}

func (c *Client) Clientset() *kubernetes.Clientset {
	return c.clientset
}

func (c *Client) RestConfig() *rest.Config {
	return c.restConfig
}

func (c *Client) Namespace() string {
	return c.namespace
}

// SpawnPod creates a challenge pod and waits for it to receive a pod IP.
// Returns PodInfo with the pod name and cluster IP on success.
func (c *Client) SpawnPod(req SpawnRequest) (*PodInfo, error) {
	// The pod-IP wait loop below can run 90s, and the cleanup deletes must
	// still have a live context after it. k8sCtx()'s 30s budget expires
	// mid-wait, which used to make the timeout cleanup a silent no-op and
	// leave the pod running (reaped only by the 3-hour hard ceiling).
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	podName := podNamePrefix + req.SessionID

	role, err := NormalizeRole(req.Role)
	if err != nil {
		return nil, err
	}
	podVolumes, containerMounts, err := buildPodVolumes(req.Volumes)
	if err != nil {
		return nil, err
	}

	var podContainers []corev1.Container

	if len(req.Containers) > 0 {
		// ── Multi-container path ──────────────────────────────────────────────
		for _, ct := range req.Containers {
			ports := make([]corev1.ContainerPort, len(ct.Ports))
			for i, p := range ct.Ports {
				ports[i] = corev1.ContainerPort{ContainerPort: int32(p), Protocol: corev1.ProtocolTCP}
			}
			var envVars []corev1.EnvVar
			for k, v := range ct.Env {
				envVars = append(envVars, corev1.EnvVar{Name: k, Value: v})
			}

			container := corev1.Container{
				Name:            sanitizeK8sName(ct.Name),
				Image:           ct.Image,
				Ports:           ports,
				Env:             envVars,
				ImagePullPolicy: corev1.PullIfNotPresent,
			}

			// Add Resource Limits
			if ct.Resources != nil {
				limits := corev1.ResourceList{}
				if ct.Resources.CPU != "" {
					if q, err := resource.ParseQuantity(ct.Resources.CPU); err == nil {
						limits[corev1.ResourceCPU] = q
					}
				}
				if ct.Resources.Memory != "" {
					if q, err := resource.ParseQuantity(ct.Resources.Memory); err == nil {
						limits[corev1.ResourceMemory] = q
					}
				}
				if len(limits) > 0 {
					container.Resources = corev1.ResourceRequirements{
						Limits: limits,
					}
				}
			}

			// Add Readiness Probe
			if ct.ReadinessProbe != nil {
				// Apply sensible defaults for zero-value probe fields.
				if ct.ReadinessProbe.TimeoutSeconds == 0 {
					ct.ReadinessProbe.TimeoutSeconds = 5
				}
				if ct.ReadinessProbe.PeriodSeconds == 0 {
					ct.ReadinessProbe.PeriodSeconds = 10
				}
				if ct.ReadinessProbe.FailureThreshold == 0 {
					ct.ReadinessProbe.FailureThreshold = 3
				}

				probe := &corev1.Probe{
					InitialDelaySeconds: int32(ct.ReadinessProbe.InitialDelaySeconds),
					PeriodSeconds:       int32(ct.ReadinessProbe.PeriodSeconds),
					TimeoutSeconds:      int32(ct.ReadinessProbe.TimeoutSeconds),
					FailureThreshold:    int32(ct.ReadinessProbe.FailureThreshold),
				}

				if ct.ReadinessProbe.HTTPGet != nil {
					probe.HTTPGet = &corev1.HTTPGetAction{
						Path: ct.ReadinessProbe.HTTPGet.Path,
						Port: intstr.FromInt(ct.ReadinessProbe.HTTPGet.Port),
					}
				} else if ct.ReadinessProbe.TCPSocket != nil {
					probe.TCPSocket = &corev1.TCPSocketAction{
						Port: intstr.FromInt(ct.ReadinessProbe.TCPSocket.Port),
					}
				} else if ct.ReadinessProbe.Exec != nil {
					probe.Exec = &corev1.ExecAction{
						Command: ct.ReadinessProbe.Exec.Command,
					}
				}

				if probe.HTTPGet != nil || probe.TCPSocket != nil || probe.Exec != nil {
					container.ReadinessProbe = probe
				}
			}

			podContainers = append(podContainers, container)
		}
	} else {
		// ── Single-container path (unchanged) ────────────────────────────────
		ports := make([]corev1.ContainerPort, len(req.Ports))
		for i, p := range req.Ports {
			ports[i] = corev1.ContainerPort{ContainerPort: int32(p), Protocol: corev1.ProtocolTCP}
		}
		podContainers = []corev1.Container{{
			Name:            "challenge",
			Image:           req.Image,
			Ports:           ports,
			ImagePullPolicy: corev1.PullIfNotPresent,
		}}
		if req.KeepAlive {
			podContainers[0].Command = []string{"sleep", "infinity"}
		}

		// Add Resource Limits
		if req.Resources != nil {
			limits := corev1.ResourceList{}
			if req.Resources.CPU != "" {
				if q, err := resource.ParseQuantity(req.Resources.CPU); err == nil {
					limits[corev1.ResourceCPU] = q
				}
			}
			if req.Resources.Memory != "" {
				if q, err := resource.ParseQuantity(req.Resources.Memory); err == nil {
					limits[corev1.ResourceMemory] = q
				}
			}
			if len(limits) > 0 {
				podContainers[0].Resources = corev1.ResourceRequirements{
					Limits: limits,
				}
			}
		}

		// Add Readiness Probe
		if req.ReadinessProbe != nil {
			// Apply sensible defaults for zero-value probe fields.
			if req.ReadinessProbe.TimeoutSeconds == 0 {
				req.ReadinessProbe.TimeoutSeconds = 5
			}
			if req.ReadinessProbe.PeriodSeconds == 0 {
				req.ReadinessProbe.PeriodSeconds = 10
			}
			if req.ReadinessProbe.FailureThreshold == 0 {
				req.ReadinessProbe.FailureThreshold = 3
			}

			probe := &corev1.Probe{
				InitialDelaySeconds: int32(req.ReadinessProbe.InitialDelaySeconds),
				PeriodSeconds:       int32(req.ReadinessProbe.PeriodSeconds),
				TimeoutSeconds:      int32(req.ReadinessProbe.TimeoutSeconds),
				FailureThreshold:    int32(req.ReadinessProbe.FailureThreshold),
			}

			if req.ReadinessProbe.HTTPGet != nil {
				probe.HTTPGet = &corev1.HTTPGetAction{
					Path: req.ReadinessProbe.HTTPGet.Path,
					Port: intstr.FromInt(req.ReadinessProbe.HTTPGet.Port),
				}
			} else if req.ReadinessProbe.TCPSocket != nil {
				probe.TCPSocket = &corev1.TCPSocketAction{
					Port: intstr.FromInt(req.ReadinessProbe.TCPSocket.Port),
				}
			} else if req.ReadinessProbe.Exec != nil {
				probe.Exec = &corev1.ExecAction{
					Command: req.ReadinessProbe.Exec.Command,
				}
			}

			if probe.HTTPGet != nil || probe.TCPSocket != nil || probe.Exec != nil {
				podContainers[0].ReadinessProbe = probe
			}
		}
	}

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      podName,
			Namespace: c.namespace,
			Labels: map[string]string{
				labelApp:         labelAppValue,
				labelSessionID:   req.SessionID,
				labelChallengeID: req.ChallengeID,
				labelUserID:      req.UserID,
				labelRole:        role,
			},
			Annotations: map[string]string{
				annotationTTL:       fmt.Sprintf("%dm", req.TTLMinutes),
				annotationCreatedAt: time.Now().UTC().Format(time.RFC3339),
			},
		},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			Containers:    podContainers,
			Volumes:       podVolumes,
			// These pods run participant-controlled code. They never need the
			// Kubernetes API, so never hand them a service account token or
			// inject Service environment variables.
			AutomountServiceAccountToken: boolPtr(false),
			EnableServiceLinks:           boolPtr(false),
			// RuntimeDefault is the containerd seccomp profile: it blocks the
			// dangerous syscalls a container escape would need while keeping
			// normal tooling working.
			SecurityContext: &corev1.PodSecurityContext{
				SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
			},
		},
	}

	if req.InternetAllowed {
		pod.Labels["nexus-internet"] = "true"
	}

	// Mount volumes into every container, including multi-container challenges.
	if len(containerMounts) > 0 {
		for i := range pod.Spec.Containers {
			pod.Spec.Containers[i].VolumeMounts = append(
				pod.Spec.Containers[i].VolumeMounts, containerMounts...,
			)
		}
	}

	// Least privilege for every container. Root inside the pod is fine, but
	// no capability beyond what the workload genuinely needs: the AttackBox
	// keeps NET_RAW so nmap's SYN/UDP scans work, challenge containers keep
	// NET_RAW and NET_BIND_SERVICE so ping-based challenges and low ports
	// keep working.
	for i := range pod.Spec.Containers {
		caps := []corev1.Capability{"NET_RAW"}
		if role != RoleEnv {
			caps = append(caps, "NET_BIND_SERVICE")
		}
		pod.Spec.Containers[i].SecurityContext = &corev1.SecurityContext{
			AllowPrivilegeEscalation: boolPtr(false),
			Capabilities: &corev1.Capabilities{
				Drop: []corev1.Capability{"ALL"},
				Add:  caps,
			},
		}
	}

	if len(req.ImagePullSecrets) > 0 {
		for _, s := range req.ImagePullSecrets {
			pod.Spec.ImagePullSecrets = append(pod.Spec.ImagePullSecrets, corev1.LocalObjectReference{Name: s})
		}
	}

	if _, err := c.clientset.CoreV1().Pods(c.namespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		return nil, fmt.Errorf("create pod: %w", err)
	}

	// Per-user network isolation: a participant's pods may reach each
	// other, and nothing else may reach them over the pod network.
	if req.UserID != "" {
		if err := c.ensureUserPolicy(ctx, req.UserID); err != nil {
			c.deletePodBestEffort(podName)
			return nil, fmt.Errorf("ensure network policy for user: %w", err)
		}
	}

	// Wait up to 90s for pod IP.
	for i := 0; i < 90; i++ {
		p, err := c.clientset.CoreV1().Pods(c.namespace).Get(ctx, podName, metav1.GetOptions{})
		if err == nil {
			if p.Status.PodIP != "" {
				log.Printf("pod %s ready: ip=%s containers=%d", podName, p.Status.PodIP, len(podContainers))
				return &PodInfo{PodName: podName, PodIP: p.Status.PodIP}, nil
			}
			// Check for Insufficient Capacity
			for _, cond := range p.Status.Conditions {
				if cond.Type == corev1.PodScheduled && cond.Status == corev1.ConditionFalse && cond.Reason == "Unschedulable" {
					c.deletePodBestEffort(podName)
					return nil, fmt.Errorf("insufficient cluster capacity: %s", cond.Message)
				}
			}
		}
		time.Sleep(time.Second)
	}

	// Cleanup on timeout.
	c.deletePodBestEffort(podName)
	return nil, fmt.Errorf("pod %s did not receive IP within 90s", podName)
}

// TerminatePod deletes a challenge pod. Idempotent — returns nil if not found.
func (c *Client) TerminatePod(sessionID string) error {
	ctx, cancel := k8sCtx()
	defer cancel()
	podName := podNamePrefix + sessionID
	userID := c.podUserID(ctx, podName)
	err := c.clientset.CoreV1().Pods(c.namespace).Delete(ctx, podName, metav1.DeleteOptions{})
	if err != nil && !isNotFound(err) {
		return fmt.Errorf("delete pod %s: %w", podName, err)
	}
	if userID != "" {
		c.releaseUserPolicy(ctx, userID)
	}
	return nil
}

// GetPodLogs returns the last tailLines of logs for a nexus-managed pod.
func (c *Client) GetPodLogs(podName string, tailLines int64) (string, error) {
	if !strings.HasPrefix(podName, podNamePrefix) {
		return "", fmt.Errorf("refusing logs for non-nexus pod %q", podName)
	}
	if tailLines <= 0 || tailLines > 2000 {
		tailLines = 100
	}
	ctx, cancel := k8sCtx()
	defer cancel()
	req := c.clientset.CoreV1().Pods(c.namespace).GetLogs(podName, &corev1.PodLogOptions{
		TailLines: &tailLines,
	})
	stream, err := req.Stream(ctx)
	if err != nil {
		return "", fmt.Errorf("stream pod logs %s: %w", podName, err)
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, 1<<20)) // cap 1 MiB
	if err != nil {
		return "", fmt.Errorf("read pod logs %s: %w", podName, err)
	}
	return string(data), nil
}

// DeletePodByName force-deletes a nexus-managed pod by its full Kubernetes name.
func (c *Client) DeletePodByName(podName string) error {
	if !strings.HasPrefix(podName, podNamePrefix) {
		return fmt.Errorf("refusing delete for non-nexus pod %q", podName)
	}
	ctx, cancel := k8sCtx()
	defer cancel()
	userID := c.podUserID(ctx, podName)
	err := c.clientset.CoreV1().Pods(c.namespace).Delete(ctx, podName, metav1.DeleteOptions{})
	if err != nil && !isNotFound(err) {
		return fmt.Errorf("delete pod %s: %w", podName, err)
	}
	if userID != "" {
		c.releaseUserPolicy(ctx, userID)
	}
	return nil
}

// GetPodStatus returns the Kubernetes pod phase string.
// Returns "not_found" if the pod does not exist.
// GetPodStatus returns the pod phase and, when the pod died, the most
// specific reason Kubernetes knows (OOMKilled, Error, Completed, Evicted,
// NodeLost) so failed sessions can record why instead of just "Failed".
func (c *Client) GetPodStatus(sessionID string) (phase, reason string, err error) {
	ctx, cancel := k8sCtx()
	defer cancel()
	pod, err := c.clientset.CoreV1().Pods(c.namespace).Get(ctx, podNamePrefix+sessionID, metav1.GetOptions{})
	if err != nil {
		if isNotFound(err) {
			return "not_found", "", nil
		}
		return "", "", err
	}
	phase = string(pod.Status.Phase)
	reason = pod.Status.Reason
	for _, cs := range pod.Status.ContainerStatuses {
		if t := cs.State.Terminated; t != nil && t.Reason != "" {
			reason = t.Reason
			break
		}
	}
	return phase, reason, nil
}

// ExtendPodTTL updates the TTL annotation on a running pod.
func (c *Client) ExtendPodTTL(sessionID string, newTotalMinutes int) error {
	ctx, cancel := k8sCtx()
	defer cancel()
	patch := fmt.Sprintf(`{"metadata":{"annotations":{%q:%q}}}`,
		annotationTTL, fmt.Sprintf("%dm", newTotalMinutes))
	_, err := c.clientset.CoreV1().Pods(c.namespace).Patch(
		ctx, podNamePrefix+sessionID, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	return err
}

// ListPods returns all nexus-managed pods (filtered by app=nexus-challenge).
func (c *Client) ListPods() ([]ResourceInfo, error) {
	ctx, cancel := k8sCtx()
	defer cancel()
	pods, err := c.clientset.CoreV1().Pods(c.namespace).List(ctx, metav1.ListOptions{
		LabelSelector: fmt.Sprintf("%s=%s", labelApp, labelAppValue),
	})
	if err != nil {
		return nil, err
	}
	out := make([]ResourceInfo, 0, len(pods.Items))
	for _, p := range pods.Items {
		out = append(out, ResourceInfo{
			SessionID: p.Labels[labelSessionID],
			Type:      "pod",
			Name:      p.Name,
			Status:    string(p.Status.Phase),
			PodIP:     p.Status.PodIP,
			Role:      p.Labels[labelRole],
			CreatedAt: p.CreationTimestamp.UTC().Format(time.RFC3339),
		})
	}
	return out, nil
}

// CleanupOrphanedPods deletes pods with expired TTL annotations or in terminal phases.
// Returns the count of pods deleted.
func (c *Client) CleanupOrphanedPods() (int, error) {
	ctx, cancel := k8sCtx()
	defer cancel()
	pods, err := c.clientset.CoreV1().Pods(c.namespace).List(ctx, metav1.ListOptions{
		LabelSelector: fmt.Sprintf("%s=%s", labelApp, labelAppValue),
	})
	if err != nil {
		return 0, err
	}

	deleted := 0
	for _, p := range pods.Items {
		if shouldClean(p) {
			if err := c.clientset.CoreV1().Pods(c.namespace).Delete(ctx, p.Name, metav1.DeleteOptions{}); err == nil {
				deleted++
				log.Printf("cleaned orphaned pod %s", p.Name)
			}
		}
	}
	return deleted, nil
}

// deletePodBestEffort removes a pod without letting an expired caller
// context (SpawnPod can wait 90s) turn the cleanup into a silent no-op.
func (c *Client) deletePodBestEffort(podName string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := c.clientset.CoreV1().Pods(c.namespace).Delete(ctx, podName, metav1.DeleteOptions{}); err != nil && !isNotFound(err) {
		log.Printf("[WARN] failed to clean up pod %s: %v", podName, err)
	}
}

// shouldClean returns true if the pod should be garbage-collected.
func shouldClean(p corev1.Pod) bool {
	if p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
		return true
	}
	ttlStr := p.Annotations[annotationTTL]
	if ttlStr != "" {
		if d, err := time.ParseDuration(ttlStr); err == nil {
			if time.Since(p.CreationTimestamp.Time) > d+5*time.Minute {
				return true
			}
		}
	}
	// Hard ceiling: 3 hours.
	return time.Since(p.CreationTimestamp.Time) > 3*time.Hour
}

// sanitizeK8sName converts arbitrary strings to RFC-1123 compliant names.
func sanitizeK8sName(name string) string {
	r := strings.ToLower(name)
	r = strings.ReplaceAll(r, "_", "-")
	r = strings.ReplaceAll(r, " ", "-")
	var b strings.Builder
	for _, c := range r {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			b.WriteRune(c)
		}
	}
	return strings.Trim(b.String(), "-")
}

// EnsureImagePullSecret creates or updates a docker-registry secret in the namespace.
func (c *Client) EnsureImagePullSecret(name, registry, user, pass string) error {
	ctx, cancel := k8sCtx()
	defer cancel()

	// Build the docker config JSON
	auth := fmt.Sprintf("%s:%s", user, pass)
	encodedAuth := b64.StdEncoding.EncodeToString([]byte(auth))
	config := fmt.Sprintf(`{"auths":{%q:{"username":%q,"password":%q,"auth":%q}}}`,
		registry, user, pass, encodedAuth)

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: c.namespace,
		},
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{
			corev1.DockerConfigJsonKey: []byte(config),
		},
	}

	_, err := c.clientset.CoreV1().Secrets(c.namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		if isNotFound(err) {
			_, err = c.clientset.CoreV1().Secrets(c.namespace).Create(ctx, secret, metav1.CreateOptions{})
			return err
		}
		return err
	}

	_, err = c.clientset.CoreV1().Secrets(c.namespace).Update(ctx, secret, metav1.UpdateOptions{})
	return err
}

func isNotFound(err error) bool {
	return err != nil && apierrors.IsNotFound(err)
}

// ExecStream attaches to a running pod and streams stdin/stdout/stderr via SPDY.
// It supports interactive TTY and window resize events.
func (c *Client) ExecStream(ctx context.Context, sessionID, containerName string, cmd []string, tty bool, stdin io.Reader, stdout, stderr io.Writer, sizeQueue remotecommand.TerminalSizeQueue) error {
	return c.execStream(ctx, sessionID, containerName, cmd, tty, stdin, stdout, stderr, sizeQueue)
}

// Exec runs a non-interactive command inside the pod and captures stdout/stderr.
func (c *Client) Exec(ctx context.Context, sessionID, containerName string, cmd []string, stdin io.Reader) (string, string, error) {
	var stdout, stderr bytes.Buffer
	err := c.ExecStream(ctx, sessionID, containerName, cmd, false, stdin, &stdout, &stderr, nil)
	return stdout.String(), stderr.String(), err
}

// WriteHomeFile writes file content directly into $HOME/<filename> inside the student pod.
func (c *Client) WriteHomeFile(ctx context.Context, sessionID, filename string, content []byte) error {
	cleanName := filepath.Base(filename)
	cmd := []string{"/bin/sh", "-c", fmt.Sprintf("cat > \"$HOME/%s\"", cleanName)}
	_, stderr, err := c.Exec(ctx, sessionID, "", cmd, bytes.NewReader(content))
	if err != nil {
		return fmt.Errorf("write home file %s: %w (stderr: %s)", cleanName, err, stderr)
	}
	return nil
}

// ReadHomeFile reads file content from $HOME/<filename> inside the student pod.
func (c *Client) ReadHomeFile(ctx context.Context, sessionID, filename string) ([]byte, error) {
	cleanName := filepath.Base(filename)
	cmd := []string{"/bin/sh", "-c", fmt.Sprintf("cat \"$HOME/%s\"", cleanName)}
	var stdout, stderr bytes.Buffer
	err := c.ExecStream(ctx, sessionID, "", cmd, false, nil, &stdout, &stderr, nil)
	if err != nil {
		return nil, fmt.Errorf("read home file %s: %w (stderr: %s)", cleanName, err, stderr.String())
	}
	return stdout.Bytes(), nil
}

// boolPtr returns a pointer to v, for the optional pointer fields in the
// Kubernetes API types.
func boolPtr(v bool) *bool { return &v }

// userPolicyName returns a DNS-1123 safe NetworkPolicy name for a user id.
func userPolicyName(userID string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(userID) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	name := strings.Trim(b.String(), "-")
	if len(name) > 40 {
		name = name[:40]
	}
	return "nexus-user-" + name
}

// podUserID reads the nexus-user-id label of a pod, or "" when it is absent.
func (c *Client) podUserID(ctx context.Context, podName string) string {
	pod, err := c.clientset.CoreV1().Pods(c.namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return ""
	}
	return pod.Labels[labelUserID]
}

// ensureUserPolicy creates (idempotently) the NetworkPolicy that lets one
// participant's pods talk to each other and to nothing else on the pod
// network. Combined with the cluster-wide policies in deploy/, another
// participant's AttackBox cannot reach this participant's challenge pods.
func (c *Client) ensureUserPolicy(ctx context.Context, userID string) error {
	_, err := c.clientset.NetworkingV1().NetworkPolicies(c.namespace).Create(ctx, userPolicy(c.namespace, userID), metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return nil
	}
	return err
}

// userPolicy is the NetworkPolicy for one participant: its pods reach each
// other on the pod network and nothing else reaches them from it.
func userPolicy(namespace, userID string) *networkingv1.NetworkPolicy {
	peer := networkingv1.NetworkPolicyPeer{
		PodSelector: &metav1.LabelSelector{MatchLabels: map[string]string{
			labelApp: labelAppValue, labelUserID: userID,
		}},
	}
	return &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      userPolicyName(userID),
			Namespace: namespace,
			Labels: map[string]string{
				labelApp:     labelAppValue,
				labelUserID:  userID,
				"managed-by": "nexus",
			},
		},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{MatchLabels: map[string]string{
				labelApp: labelAppValue, labelUserID: userID,
			}},
			PolicyTypes: []networkingv1.PolicyType{
				networkingv1.PolicyTypeIngress, networkingv1.PolicyTypeEgress,
			},
			Ingress: []networkingv1.NetworkPolicyIngressRule{{From: []networkingv1.NetworkPolicyPeer{peer}}},
			Egress:  []networkingv1.NetworkPolicyEgressRule{{To: []networkingv1.NetworkPolicyPeer{peer}}},
		},
	}
}

// releaseUserPolicy deletes the per-user NetworkPolicy once the user has no
// pods left.
func (c *Client) releaseUserPolicy(ctx context.Context, userID string) {
	pods, err := c.clientset.CoreV1().Pods(c.namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labelUserID + "=" + userID,
	})
	if err != nil {
		return
	}
	for _, pod := range pods.Items {
		// A pod that is still terminating will be gone shortly; keeping the
		// policy until then would leak one policy per user forever.
		if pod.DeletionTimestamp == nil {
			return
		}
	}
	err = c.clientset.NetworkingV1().NetworkPolicies(c.namespace).Delete(ctx, userPolicyName(userID), metav1.DeleteOptions{})
	if err != nil && !isNotFound(err) {
		log.Printf("delete network policy for user %s: %v", userID, err)
	}
}
