#!/usr/bin/env bash
# Runs as root inside the guest.
# Installs containerd and a single-node Kubernetes cluster with kubeadm,
# with the systemd cgroup driver in both the kubelet and containerd.
#
# Usage: install.sh v1.31
set -euxo pipefail

k8s_minor=$1
export DEBIAN_FRONTEND=noninteractive

# The community package repository starts at v1.24.
install_packages() {
	mkdir -p /etc/apt/keyrings
	curl -fsSL "https://pkgs.k8s.io/core:/stable:/$k8s_minor/deb/Release.key" |
		gpg --dearmor --yes -o /etc/apt/keyrings/kubernetes.gpg
	echo "deb [signed-by=/etc/apt/keyrings/kubernetes.gpg] https://pkgs.k8s.io/core:/stable:/$k8s_minor/deb/ /" \
		>/etc/apt/sources.list.d/kubernetes.list
	apt-get update -q
	apt-get install -y -q kubelet kubeadm kubectl
	apt-mark hold kubelet kubeadm kubectl
}

# Older releases are installed from the published binaries,
# with the two systemd unit files the packages would have brought.
install_binaries() {
	local version=$1 cni=v1.1.1 crictl=v1.23.0 release=https://dl.k8s.io/release

	apt-get install -y -q socat ebtables ethtool
	mkdir -p /opt/cni/bin
	curl -fsSL "https://github.com/containernetworking/plugins/releases/download/$cni/cni-plugins-linux-amd64-$cni.tgz" |
		tar -C /opt/cni/bin -xz
	curl -fsSL "https://github.com/kubernetes-sigs/cri-tools/releases/download/$crictl/crictl-$crictl-linux-amd64.tar.gz" |
		tar -C /usr/bin -xz

	for b in kubeadm kubelet kubectl; do
		curl -fsSL -o "/usr/bin/$b" "$release/$version/bin/linux/amd64/$b"
		echo "$(curl -fsSL "$release/$version/bin/linux/amd64/$b.sha256")  /usr/bin/$b" | sha256sum -c -
		chmod +x "/usr/bin/$b"
	done

	cat >/etc/systemd/system/kubelet.service <<-'EOF'
		[Unit]
		Description=kubelet: The Kubernetes Node Agent
		Wants=network-online.target
		After=network-online.target

		[Service]
		ExecStart=/usr/bin/kubelet
		Restart=always
		StartLimitInterval=0
		RestartSec=10

		[Install]
		WantedBy=multi-user.target
	EOF
	mkdir -p /etc/systemd/system/kubelet.service.d
	cat >/etc/systemd/system/kubelet.service.d/10-kubeadm.conf <<-'EOF'
		[Service]
		Environment="KUBELET_KUBECONFIG_ARGS=--bootstrap-kubeconfig=/etc/kubernetes/bootstrap-kubelet.conf --kubeconfig=/etc/kubernetes/kubelet.conf"
		Environment="KUBELET_CONFIG_ARGS=--config=/var/lib/kubelet/config.yaml"
		EnvironmentFile=-/var/lib/kubelet/kubeadm-flags.env
		EnvironmentFile=-/etc/default/kubelet
		ExecStart=
		ExecStart=/usr/bin/kubelet $KUBELET_KUBECONFIG_ARGS $KUBELET_CONFIG_ARGS $KUBELET_KUBEADM_ARGS $KUBELET_EXTRA_ARGS
	EOF
	systemctl daemon-reload
	systemctl enable --now kubelet
}

# cloud-init may still hold the apt lock on a first boot.
cloud-init status --wait || true

swapoff -a
printf 'overlay\nbr_netfilter\n' >/etc/modules-load.d/k8s.conf
modprobe overlay
modprobe br_netfilter
cat >/etc/sysctl.d/k8s.conf <<EOF
net.bridge.bridge-nf-call-iptables = 1
net.bridge.bridge-nf-call-ip6tables = 1
net.ipv4.ip_forward = 1
EOF
sysctl --system >/dev/null

# No upgrade: the kernel must stay the one the image shipped.
apt-get update -q
apt-get install -y -q containerd conntrack ca-certificates curl gpg

# containerd defaults to the cgroupfs driver; the kubelet below uses systemd, and the two must agree.
mkdir -p /etc/containerd
containerd config default >/etc/containerd/config.toml
sed -i 's/SystemdCgroup = false/SystemdCgroup = true/' /etc/containerd/config.toml
grep -q 'SystemdCgroup = true' /etc/containerd/config.toml
systemctl restart containerd

case $k8s_minor in
v1.23)
	install_binaries v1.23.17
	kubeadm_api=v1beta3
	;;
*)
	install_packages
	kubeadm_api=v1beta4
	;;
esac

# A bridge network on the one node is enough to make it Ready.
mkdir -p /etc/cni/net.d
cat >/etc/cni/net.d/10-bridge.conflist <<EOF
{
  "cniVersion": "1.0.0",
  "name": "bridge",
  "plugins": [
    {
      "type": "bridge",
      "bridge": "cni0",
      "isGateway": true,
      "ipMasq": true,
      "ipam": {
        "type": "host-local",
        "ranges": [[{"subnet": "10.244.0.0/16"}]],
        "routes": [{"dst": "0.0.0.0/0"}]
      }
    },
    {"type": "portmap", "capabilities": {"portMappings": true}}
  ]
}
EOF

cat >kubeadm.yaml <<EOF
apiVersion: kubeadm.k8s.io/$kubeadm_api
kind: ClusterConfiguration
kubernetesVersion: $(kubeadm version -o short)
networking:
  podSubnet: 10.244.0.0/16
---
apiVersion: kubelet.config.k8s.io/v1beta1
kind: KubeletConfiguration
cgroupDriver: systemd
EOF
kubeadm init --config kubeadm.yaml

export KUBECONFIG=/etc/kubernetes/admin.conf
# The taint on the one node was renamed between releases; whichever is absent is not an error.
kubectl taint nodes --all node-role.kubernetes.io/control-plane- || true
kubectl taint nodes --all node-role.kubernetes.io/master- || true
kubectl wait --for=condition=Ready node --all --timeout=180s
kubectl get nodes -o wide
