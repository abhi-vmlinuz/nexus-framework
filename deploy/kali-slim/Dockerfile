# Slim Kali container image for Nexus AttackBox (nexus-role=env).
# Intentionally omits systemd, sshd, and code-server; nexus-engine runs
# `sleep infinity` and attaches an interactive bash PTY via kubelet exec.
FROM kalilinux/kali-rolling:latest

ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update && apt-get install -y --no-install-recommends \
    bash \
    ca-certificates \
    curl \
    wget \
    netcat-openbsd \
    nmap \
    dnsutils \
    iputils-ping \
    iproute2 \
    openssh-client \
    python3 \
    python3-pip \
    python3-requests \
    gcc \
    gdb \
    binutils \
    file \
    jq \
    git \
    nano \
    vim-tiny \
    unzip \
    sqlmap \
    gobuster \
    john \
    && rm -rf /var/lib/apt/lists/*

# nmap ships with file capabilities (cap_net_admin, cap_net_bind_service,
# cap_net_raw). Nexus pods drop everything but NET_RAW, and Linux refuses
# to execve a file whose file capabilities are not all in the bounding set
# (EPERM). The shell already runs as root with NET_RAW, so strip them.
RUN setcap -r /usr/lib/nmap/nmap

RUN useradd -m -s /bin/bash kali && mkdir -p /workspace && chown kali:kali /workspace
WORKDIR /workspace

CMD ["sleep", "infinity"]
