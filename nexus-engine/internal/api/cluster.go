package api

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ClusterPodInfo is the JSON model for the Cluster tab.
type ClusterPodInfo struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	Ready       string `json:"ready"`
	Restarts    int    `json:"restarts"`
	CPUUsage    string `json:"cpu_usage"`
	MemoryUsage string `json:"memory_usage"`
	AgeSeconds  int    `json:"age_seconds"`
	Error       string `json:"error"`
}

// ClusterNodeInfo is the JSON model for the Cluster tab.
type ClusterNodeInfo struct {
	Name          string `json:"name"`
	Status        string `json:"status"`
	CPUPercent    int    `json:"cpu_percent"`
	MemoryPercent int    `json:"memory_percent"`
	PodsReady     int    `json:"pods_ready"`
	PodsMax       int    `json:"pods_max"`
}

// NetworkPolicyInfo is the JSON model for the Cluster tab.
type NetworkPolicyInfo struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Status    string `json:"status"`
}

func (h *adminHandler) GetClusterPods(c *gin.Context) {
	if h.d.K8s == nil {
		c.JSON(http.StatusOK, gin.H{"pods": []any{}, "namespace": ""})
		return
	}

	clientset := h.d.K8s.Clientset()
	namespace := h.d.Cfg.K3sNamespace
	ctx := context.Background()

	pods, err := clientset.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var result = []ClusterPodInfo{}
	for _, p := range pods.Items {
		ready := "0/0"
		restarts := 0
		if len(p.Status.ContainerStatuses) > 0 {
			readyCount := 0
			for _, cs := range p.Status.ContainerStatuses {
				if cs.Ready {
					readyCount++
				}
				restarts += int(cs.RestartCount)
			}
			ready = fmt.Sprintf("%d/%d", readyCount, len(p.Status.ContainerStatuses))
		}

		reason := ""
		if p.Status.Phase == "Failed" || p.Status.Phase == "Unknown" {
			reason = p.Status.Reason
		}
		for _, cs := range p.Status.ContainerStatuses {
			if cs.State.Waiting != nil {
				reason = cs.State.Waiting.Reason
			} else if cs.State.Terminated != nil {
				reason = cs.State.Terminated.Reason
			}
		}

		result = append(result, ClusterPodInfo{
			Name:        p.Name,
			Status:      string(p.Status.Phase),
			Ready:       ready,
			Restarts:    restarts,
			CPUUsage:    "-", // Metrics-server integration would go here
			MemoryUsage: "-",
			AgeSeconds:  int(time.Since(p.CreationTimestamp.Time).Seconds()),
			Error:       reason,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"namespace": namespace,
		"pods":      result,
	})
}

func (h *adminHandler) GetClusterNodes(c *gin.Context) {
	if h.d.K8s == nil {
		c.JSON(http.StatusOK, gin.H{"nodes": []any{}})
		return
	}

	clientset := h.d.K8s.Clientset()
	ctx := context.Background()

	nodes, err := clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var result = []ClusterNodeInfo{}
	for _, n := range nodes.Items {
		status := "Unknown"
		for _, cond := range n.Status.Conditions {
			if cond.Type == "Ready" {
				if cond.Status == "True" {
					status = "Ready"
				} else {
					status = "NotReady"
				}
			}
		}

		result = append(result, ClusterNodeInfo{
			Name:          n.Name,
			Status:        status,
			CPUPercent:    0, // Metrics-server integration would go here
			MemoryPercent: 0,
			PodsReady:     0, // Would need to count pods on this node
			PodsMax:       int(n.Status.Allocatable.Pods().Value()),
		})
	}

	c.JSON(http.StatusOK, gin.H{"nodes": result})
}

func (h *adminHandler) GetNetworkPolicies(c *gin.Context) {
	if h.d.K8s == nil {
		c.JSON(http.StatusOK, gin.H{"policies": []NetworkPolicyInfo{}})
		return
	}

	clientset := h.d.K8s.Clientset()
	namespace := h.d.Cfg.K3sNamespace
	ctx := context.Background()

	policies, err := clientset.NetworkingV1().NetworkPolicies(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var result = []NetworkPolicyInfo{}
	for _, p := range policies.Items {
		result = append(result, NetworkPolicyInfo{
			Name:      p.Name,
			Namespace: p.Namespace,
			Status:    "active",
		})
	}

	c.JSON(http.StatusOK, gin.H{"policies": result})
}

// GetClusterImages lists the image references kubelet reports on the nodes, so
// an admin can pick an environment image that is actually present instead of
// typing a reference that will fail to pull. Digest-only entries are skipped:
// they are not usable as a runnable reference.
func (h *adminHandler) GetClusterImages(c *gin.Context) {
	images := []string{}
	if h.d.K8s == nil {
		c.JSON(http.StatusOK, gin.H{"images": images})
		return
	}

	clientset := h.d.K8s.Clientset()
	nodes, err := clientset.CoreV1().Nodes().List(context.Background(), metav1.ListOptions{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	seen := map[string]bool{}
	for _, n := range nodes.Items {
		for _, img := range n.Status.Images {
			for _, name := range img.Names {
				if strings.Contains(name, "@sha256:") || strings.HasPrefix(name, "sha256:") {
					continue
				}
				if !seen[name] {
					seen[name] = true
					images = append(images, name)
				}
			}
		}
	}
	sort.Strings(images)
	c.JSON(http.StatusOK, gin.H{"images": images})
}

// ─── Capacity guards (ResourceQuota / LimitRange) ────────────────────────────
//
// The quota is what actually stops the cluster from being overrun, but until
// now it existed only as YAML applied by setup.sh. On event day that means SSH
// to raise a limit, which is exactly what we are trying to avoid. These
// endpoints read and change the live objects; the engine is the only thing
// allowed to touch them.

// QuotaInfo is one ResourceQuota.
type QuotaInfo struct {
	Name string            `json:"name"`
	Hard map[string]string `json:"hard"`
	Used map[string]string `json:"used"`
}

// LimitRangeInfo is the default request/limit for containers.
type LimitRangeInfo struct {
	Name                 string `json:"name"`
	DefaultCPU           string `json:"default_cpu"`
	DefaultMemory        string `json:"default_memory"`
	DefaultRequestCPU    string `json:"default_request_cpu"`
	DefaultRequestMemory string `json:"default_request_memory"`
}

// GetQuotas returns the namespace's quotas and limit ranges, with current use.
func (h *adminHandler) GetQuotas(c *gin.Context) {
	quotas := []QuotaInfo{}
	limits := []LimitRangeInfo{}
	if h.d.K8s == nil {
		c.JSON(http.StatusOK, gin.H{"quotas": quotas, "limit_ranges": limits})
		return
	}

	clientset := h.d.K8s.Clientset()
	namespace := h.d.Cfg.K3sNamespace
	ctx := context.Background()

	qList, err := clientset.CoreV1().ResourceQuotas(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, q := range qList.Items {
		info := QuotaInfo{Name: q.Name, Hard: map[string]string{}, Used: map[string]string{}}
		for k, v := range q.Spec.Hard {
			info.Hard[string(k)] = v.String()
		}
		for k, v := range q.Status.Used {
			info.Used[string(k)] = v.String()
		}
		quotas = append(quotas, info)
	}

	lList, err := clientset.CoreV1().LimitRanges(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, l := range lList.Items {
		for _, item := range l.Spec.Limits {
			if item.Type != corev1.LimitTypeContainer {
				continue
			}
			info := LimitRangeInfo{Name: l.Name}
			if v, ok := item.Default[corev1.ResourceCPU]; ok {
				info.DefaultCPU = v.String()
			}
			if v, ok := item.Default[corev1.ResourceMemory]; ok {
				info.DefaultMemory = v.String()
			}
			if v, ok := item.DefaultRequest[corev1.ResourceCPU]; ok {
				info.DefaultRequestCPU = v.String()
			}
			if v, ok := item.DefaultRequest[corev1.ResourceMemory]; ok {
				info.DefaultRequestMemory = v.String()
			}
			limits = append(limits, info)
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"namespace":    namespace,
		"quotas":       quotas,
		"limit_ranges": limits,
	})
}

// UpdateQuotaRequest sets any subset of a quota's hard limits. An empty value
// removes that key from the quota, which is how you stop enforcing one.
type UpdateQuotaRequest struct {
	Hard map[string]string `json:"hard" binding:"required"`
}

// UpdateQuota patches a ResourceQuota. Quantities are validated by the API
// server, but a bad quantity is rejected here first with a 400 so the admin
// sees which key was wrong.
func (h *adminHandler) UpdateQuota(c *gin.Context) {
	name := c.Param("name")
	var req UpdateQuotaRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if len(req.Hard) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "hard must not be empty"})
		return
	}
	for k, v := range req.Hard {
		if _, err := resource.ParseQuantity(v); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": fmt.Sprintf("invalid quantity for %q: %v", k, err),
			})
			return
		}
	}
	if h.d.K8s == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "kubernetes client unavailable"})
		return
	}

	clientset := h.d.K8s.Clientset()
	namespace := h.d.Cfg.K3sNamespace
	ctx := context.Background()

	quota, err := clientset.CoreV1().ResourceQuotas(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": fmt.Sprintf("quota %q not found", name)})
		return
	}
	if quota.Spec.Hard == nil {
		quota.Spec.Hard = corev1.ResourceList{}
	}
	for k, v := range req.Hard {
		key := corev1.ResourceName(k)
		if v == "" {
			delete(quota.Spec.Hard, key)
			continue
		}
		quota.Spec.Hard[key] = resource.MustParse(v)
	}
	updated, err := clientset.CoreV1().ResourceQuotas(namespace).Update(ctx, quota, metav1.UpdateOptions{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	hard := map[string]string{}
	for k, v := range updated.Spec.Hard {
		hard[string(k)] = v.String()
	}
	c.JSON(http.StatusOK, gin.H{"message": "quota updated", "name": updated.Name, "hard": hard})
}

// UpdateLimitRangeRequest sets the container defaults. Empty fields are left
// unchanged, so a caller can change memory without touching CPU.
type UpdateLimitRangeRequest struct {
	DefaultCPU           *string `json:"default_cpu,omitempty"`
	DefaultMemory        *string `json:"default_memory,omitempty"`
	DefaultRequestCPU    *string `json:"default_request_cpu,omitempty"`
	DefaultRequestMemory *string `json:"default_request_memory,omitempty"`
}

func (h *adminHandler) UpdateLimitRange(c *gin.Context) {
	name := c.Param("name")
	var req UpdateLimitRangeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	for label, v := range map[string]*string{
		"default_cpu":            req.DefaultCPU,
		"default_memory":         req.DefaultMemory,
		"default_request_cpu":    req.DefaultRequestCPU,
		"default_request_memory": req.DefaultRequestMemory,
	} {
		if v != nil {
			if _, err := resource.ParseQuantity(*v); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{
					"error": fmt.Sprintf("invalid quantity for %q: %v", label, err),
				})
				return
			}
		}
	}
	if h.d.K8s == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "kubernetes client unavailable"})
		return
	}

	clientset := h.d.K8s.Clientset()
	namespace := h.d.Cfg.K3sNamespace
	ctx := context.Background()

	lr, err := clientset.CoreV1().LimitRanges(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": fmt.Sprintf("limitrange %q not found", name)})
		return
	}

	changed := false
	for i, item := range lr.Spec.Limits {
		if item.Type != corev1.LimitTypeContainer {
			continue
		}
		if item.Default == nil {
			lr.Spec.Limits[i].Default = corev1.ResourceList{}
		}
		if item.DefaultRequest == nil {
			lr.Spec.Limits[i].DefaultRequest = corev1.ResourceList{}
		}
		if req.DefaultCPU != nil {
			lr.Spec.Limits[i].Default[corev1.ResourceCPU] = resource.MustParse(*req.DefaultCPU)
		}
		if req.DefaultMemory != nil {
			lr.Spec.Limits[i].Default[corev1.ResourceMemory] = resource.MustParse(*req.DefaultMemory)
		}
		if req.DefaultRequestCPU != nil {
			lr.Spec.Limits[i].DefaultRequest[corev1.ResourceCPU] = resource.MustParse(*req.DefaultRequestCPU)
		}
		if req.DefaultRequestMemory != nil {
			lr.Spec.Limits[i].DefaultRequest[corev1.ResourceMemory] = resource.MustParse(*req.DefaultRequestMemory)
		}
		changed = true
	}
	if !changed {
		c.JSON(http.StatusBadRequest, gin.H{"error": "limitrange has no Container limits to update"})
		return
	}

	if _, err := clientset.CoreV1().LimitRanges(namespace).Update(ctx, lr, metav1.UpdateOptions{}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "limit range updated", "name": lr.Name})
}
