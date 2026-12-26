#!/usr/bin/env bash
set -euo pipefail

image_url=https://cloud-images.ubuntu.com/releases/noble/release-20261017/ubuntu-24.04-server-cloudimg-amd64.img
image_sha256=04e8f2461a16a44e78a370284471f29616cdd9baf1893df25807b71f985b6c94
docker_version=28.5.2
docker_sha256=ea90cfd12e1eeb12aa1c971741adb8bd4ed88e2a574eaac13f5029a1dbc6300d
sim_base_pinned=gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
isolate_pinned=debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
memory_mib=8192
cpus=3
disk=24G
ssh_port=2222
vm="${RUNNER_TEMP:?}/vm"
share="$RUNNER_TEMP/vm-share"

check_runner() {
	ok=1
	[ "$(uname -m)" = x86_64 ] || { echo "::error::The test image and the VM are amd64; this runner is $(uname -m)."; ok=0; }
	[ -e /dev/kvm ] || { echo "::error::This runner has no /dev/kvm, so Docker's VM can't run with hardware virtualization."; ok=0; }
	mem=$(awk '$1 == "MemTotal:" { print int($2 / 1024) }' /proc/meminfo)
	[ "$mem" -ge $((memory_mib + 2048)) ] || { echo "::error::The runner has $mem MiB of memory, too little for the VM's $memory_mib MiB and Proctor beside it."; ok=0; }
	[ "$(nproc)" -gt "$cpus" ] || { echo "::error::The runner has $(nproc) CPUs; the VM takes $cpus and Proctor needs one more."; ok=0; }
	for tool in curl docker scp sha256sum ssh ssh-keygen; do
		command -v "$tool" >/dev/null 2>&1 || { echo "::error::$tool isn't on this runner."; ok=0; }
	done
	echo "Docker Engine $(docker version --format '{{.Server.Version}}') on the runner, $mem MiB of memory, $(nproc) CPUs, $(uname -m)"
	test "$ok" = 1
}

install_qemu() {
	echo 'KERNEL=="kvm", GROUP="kvm", MODE="0666", OPTIONS+="static_node=kvm"' | sudo tee /etc/udev/rules.d/99-kvm4all.rules >/dev/null
	sudo udevadm control --reload-rules
	sudo udevadm trigger --name-match=kvm
	test -r /dev/kvm && test -w /dev/kvm
	sudo apt-get update -q
	sudo apt-get install -y -q --no-install-recommends qemu-system-x86 qemu-utils cloud-image-utils
	qemu-system-x86_64 --version | sed -n 1p
}

fetch_images() {
	rm -rf "$vm"
	mkdir -p "$vm"
	curl -fsSL --proto '=https' --tlsv1.2 --retry 3 -o "$vm/base.img" "$image_url"
	echo "$image_sha256  $vm/base.img" | sha256sum --check --strict
	curl -fsSL --proto '=https' --tlsv1.2 --retry 3 -o "$vm/docker.tgz" "https://download.docker.com/linux/static/stable/x86_64/docker-$docker_version.tgz"
	echo "$docker_sha256  $vm/docker.tgz" | sha256sum --check --strict
	docker pull --quiet "$sim_base_pinned"
	docker tag "$sim_base_pinned" "$SIM_BASE_IMAGE"
	docker pull --quiet "$isolate_pinned"
	docker tag "$isolate_pinned" "$ISOLATE_IMAGE"
	docker save -o "$vm/images.tar" "$SIM_BASE_IMAGE" "$ISOLATE_IMAGE"
	docker image inspect --format '{{.Id}}' "$SIM_BASE_IMAGE" > "$vm/sim-base.id"
	docker image inspect --format '{{.Id}}' "$ISOLATE_IMAGE" > "$vm/isolate.id"
}

boot() {
	mkdir -p "$share"
	chmod 0700 "$share"
	cd "$vm"
	ssh-keygen -q -t ed25519 -N '' -C runner -f client-key
	ssh-keygen -q -t ed25519 -N '' -C zest-proctor-vm -f host-key
	printf '[127.0.0.1]:%s %s\n' "$ssh_port" "$(cut -d' ' -f1-2 host-key.pub)" > known_hosts
	printf '%s\n' \
		'Host vm' \
		'  HostName 127.0.0.1' \
		"  Port $ssh_port" \
		'  User ubuntu' \
		"  IdentityFile $vm/client-key" \
		'  IdentitiesOnly yes' \
		'  BatchMode yes' \
		'  StrictHostKeyChecking yes' \
		"  UserKnownHostsFile $vm/known_hosts" \
		'  ForwardAgent no' \
		'  ForwardX11 no' \
		'  ConnectTimeout 5' \
		'  ServerAliveInterval 30' \
		'  ServerAliveCountMax 10' \
		'  LogLevel ERROR' > ssh_config
	{
		echo '#cloud-config'
		echo 'ssh_pwauth: false'
		echo 'ssh_deletekeys: true'
		echo 'ssh_genkeytypes: [ed25519]'
		echo 'ssh_keys:'
		echo '  ed25519_private: |'
		sed 's/^/    /' host-key
		echo "  ed25519_public: $(cat host-key.pub)"
		echo "ssh_authorized_keys: [\"$(cat client-key.pub)\"]"
		echo 'bootcmd:'
		echo '  - [systemctl, mask, --now, apt-daily.timer, apt-daily-upgrade.timer, unattended-upgrades.service]'
	} > user-data
	printf 'instance-id: zest-proctor-vm\nlocal-hostname: zest-proctor-vm\n' > meta-data
	cloud-localds seed.img user-data meta-data
	rm -f host-key user-data
	qemu-img create -q -f qcow2 -F qcow2 -b "$vm/base.img" "$vm/disk.qcow2" "$disk"
	fwd="hostfwd=tcp:127.0.0.1:$ssh_port-:22,hostfwd=tcp:127.0.0.1:$VM_PORT_BASE-:$VM_PORT_BASE"
	qemu-system-x86_64 -name zest-proctor-vm -machine q35,accel=kvm -cpu host -smp "$cpus" -m "$memory_mib" \
		-drive "file=$vm/disk.qcow2,if=virtio,cache=unsafe,discard=unmap" \
		-drive "file=$vm/seed.img,if=virtio,format=raw,readonly=on" \
		-netdev "user,id=net0,ipv6=off,restrict=on,$fwd" -device virtio-net-pci,netdev=net0 \
		-virtfs "local,path=$share,mount_tag=zestshare,security_model=none,id=zestshare" \
		-device virtio-rng-pci -display none -serial "file:$vm/serial.log" -daemonize -pidfile "$vm/vm.pid"
	start=$(date +%s)
	until ssh -F "$vm/ssh_config" vm true 2>/dev/null; do
		if [ $(( $(date +%s) - start )) -ge 300 ]; then
			tail -n 60 "$vm/serial.log"
			echo "::error::The VM didn't answer SSH within 300 seconds."
			exit 1
		fi
		sleep 3
	done
	status=0
	ssh -F "$vm/ssh_config" vm 'cloud-init status --wait' || status=$?
	if [ "$status" -ne 0 ]; then
		ssh -F "$vm/ssh_config" vm 'cloud-init status --long' || true
		echo "::error::cloud-init in the VM ended with status $status, not 0."
		exit 1
	fi
	echo "the VM answered SSH after $(( $(date +%s) - start )) s: $(ssh -F "$vm/ssh_config" vm 'uname -sr')"
}

clock_gap() {
	before=$(date +%s%3N)
	theirs=$(ssh -F "$vm/ssh_config" vm 'date +%s%3N')
	after=$(date +%s%3N)
	echo "$1, the VM's clock is between $((theirs - after)) and $((theirs - before)) ms ahead of the runner's"
}

set_clock() {
	clock_gap "After the boot"
	{ sleep 3; date +%s.%N; } | ssh -F "$vm/ssh_config" vm "sudo sh -c 'read -r now && date -u -s \"@\$now\"' >/dev/null"
	clock_gap "Once set"
	[ "$theirs" -ge "$before" ] && [ "$theirs" -le "$after" ] || { echo "::error::The VM's clock doesn't follow the runner's, which gives the files in the shared folder their times."; exit 1; }
}

require_same() {
	[ "$2" = "$3" ] || { echo "::error::$1 is '$2', not '$3'."; exit 1; }
}

start_docker() {
	cd "$vm"
	set_clock
	ssh -F "$vm/ssh_config" vm "sudo mkdir -p '$share' && sudo mount -t 9p -o trans=virtio,version=9p2000.L,msize=524288,cache=none zestshare '$share'"
	probe="probe-$GITHUB_RUN_ID"
	echo "$probe" > "$share/probe"
	seen=$(ssh -F "$vm/ssh_config" vm "sudo cat '$share/probe'")
	require_same "What the VM reads in the shared folder's probe file" "$seen" "$probe"
	ssh -F "$vm/ssh_config" vm "echo back | sudo tee '$share/probe-back' >/dev/null"
	seen=$(cat "$share/probe-back")
	require_same "What the runner reads in the probe file the VM wrote" "$seen" back
	rm -f "$share/probe" "$share/probe-back"
	scp -q -F "$vm/ssh_config" docker.tgz vm:/tmp/docker.tgz
	ssh -F "$vm/ssh_config" vm 'sudo tar -xzf /tmp/docker.tgz -C /usr/local/bin --strip-components=1 --no-same-owner && rm -f /tmp/docker.tgz && sudo groupadd --system docker && sudo usermod -aG docker ubuntu'
	printf '%s\n' \
		'[Unit]' \
		'Description=Docker Engine' \
		'After=network-online.target' \
		'Wants=network-online.target' \
		'[Service]' \
		'Type=notify' \
		'ExecStart=/usr/local/bin/dockerd -H unix:///var/run/docker.sock --group docker' \
		'Delegate=yes' \
		'KillMode=process' \
		'LimitNOFILE=infinity' \
		'LimitNPROC=infinity' \
		'TasksMax=infinity' \
		'OOMScoreAdjust=-500' \
		'[Install]' \
		'WantedBy=multi-user.target' | ssh -F "$vm/ssh_config" vm 'sudo tee /etc/systemd/system/docker.service >/dev/null && sudo systemctl daemon-reload && sudo systemctl enable --now docker'
	ssh -F "$vm/ssh_config" -f -N -o ExitOnForwardFailure=yes -L "$vm/docker.sock:/var/run/docker.sock" vm
	export DOCKER_HOST="unix://$vm/docker.sock"
	tries=0
	until docker version >/dev/null 2>&1; do
		tries=$((tries + 1))
		[ "$tries" -lt 30 ] || { echo "::error::Docker in the VM didn't answer on $DOCKER_HOST."; exit 1; }
		sleep 1
	done
	docker load -i "$vm/images.tar"
	rm -f "$vm/images.tar"
	for image in sim-base:"$SIM_BASE_IMAGE" isolate:"$ISOLATE_IMAGE"; do
		loaded=$(docker image inspect --format '{{.Id}}' "${image#*:}")
		pulled=$(cat "$vm/${image%%:*}.id")
		require_same "The VM's ID of ${image#*:}" "$loaded" "$pulled"
	done
	echo "Docker Engine $(docker version --format '{{.Server.Version}}') in the VM ($(docker info --format '{{.NCPU}} CPUs, {{.KernelVersion}}')), its socket at $DOCKER_HOST, $share shared at the same path"
}

guard_runner() {
	own=unix:///var/run/docker.sock
	ids=$(docker -H "$own" ps -aq --no-trunc) || { echo "::error::Couldn't read the runner's own Docker, so this job can't show that it runs nothing."; exit 1; }
	bad=0
	for id in $ids; do
		echo "::error::The runner's own Docker runs a container: $(docker -H "$own" inspect --format '{{.Name}} {{.Config.Image}}' "$id")"
		bad=1
	done
	if docker -H "$own" image inspect "$TEST_IMAGE" >/dev/null 2>&1; then
		echo "::error::The runner's own Docker holds the test image $TEST_IMAGE."
		bad=1
	fi
	case "${DOCKER_HOST:-}" in
		"$own" | unix:///run/docker.sock | '') echo "::error::DOCKER_HOST is '${DOCKER_HOST:-}', the runner's own Docker, not the VM's"; bad=1 ;;
		*)
			theirs=$(docker info --format '{{.ID}}') || { echo "::error::Couldn't read the VM's Docker at $DOCKER_HOST."; exit 1; }
			mine=$(docker -H "$own" info --format '{{.ID}}')
			[ "$theirs" != "$mine" ] || { echo "::error::$DOCKER_HOST is the runner's own Docker, not the VM's"; bad=1; }
			;;
	esac
	[ "$bad" -eq 0 ] || { echo "::error::Code from the tested commit must never reach the runner's own Docker, so this job fails here."; exit 1; }
	echo "the runner's own Docker runs no container and holds no test image; the tested code's Docker is the VM's at $DOCKER_HOST"
}

case ${1:-} in
check) check_runner ;;
install) install_qemu ;;
fetch) fetch_images ;;
boot) boot ;;
docker) start_docker ;;
guard) guard_runner ;;
*)
	echo "usage: scripts/proctor-vm.sh check|install|fetch|boot|docker|guard" >&2
	echo "  the steps that give the Docker suite a Docker of its own in a VM on a GitHub runner, in this order" >&2
	exit 2
	;;
esac
