#!/bin/bash

VM_DIR="/srv/vm"
VM_SSH_DIR="$VM_DIR/ssh"
VM_SSH_KEY="$VM_SSH_DIR/id_ed25519"

BIN_DIR="/test/bin"
DOCKER_HOST_LOCAL_BIN="/tmp/dockerHost"

USER_NAME="user"
USER_PASS='$6$9iPaQLeSVIHOF7vu$nL8/MEm/Jom7ULloOcDq63btlCZKmnBya1XCvjGext6Rz5n.4zEFnJ1sZDIkX.L/Zs6w1hWjY713qESFQ8MOQ/'

err_exit() {
	printf "Error: %s\n" "${1-Unknown error}" >&2
	exit ${2-1}
}

# check docker is installed and enable docker
check_docker() {
	ip_address=$1
	if [[ -z $ip_address ]]; then
		err_exit "No IP address provided to check_docker function"
	fi
	ssh -i $VM_SSH_KEY -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR root@$ip_address <<EOF
		set -e
		if ! command -v docker &> /dev/null; then
			echo "Docker is not installed. Installing Docker..."
			pacman -Syu --noconfirm docker
		else
			echo "Docker is already installed."
		fi
		if ! systemctl is-active --quiet docker; then
			echo "Docker is not running. Starting Docker..."
			systemctl start docker
			systemctl enable docker
		else
			echo "Docker is already running."
		fi
EOF
	if [[ $? -ne 0 ]]; then
		err_exit "Failed to check or install Docker on $ip_address"
	fi
}

setup_wait_for_ip_script() {
	ip_address=$1
	if [[ -z $ip_address ]]; then
		err_exit "No IP address provided to setup_wait_for_ip_script function"
	fi
	ssh -i $VM_SSH_KEY -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR root@$ip_address <<-EOF
		set -e
		echo "Setting up wait_for_ip.sh script..."
		cat <<'END_SCRIPT' > /usr/local/bin/wait_for_ip.sh
interface=enp7s0
timeout=30
interval=1

for ((i=0; i<timeout; i+=interval)); do
	if ip addr show $interface | grep -q "inet "; then
		echo "IP address is up"
		for ((j=0; j<timeout; j+=interval)); do
			if drill -Q google.com > /dev/null 2>&1; then
				echo "DNS is up"
				exit 0
			fi	
			sleep $interval
		done
		echo "DNS is not up after $timeout seconds"
		exit 1
	fi
	sleep $interval
done
echo "IP address is not up after $timeout seconds"
exit 1
END_SCRIPT
		chmod +x /usr/local/bin/wait_for_ip.sh
	EOF
	if [[ $? -ne 0 ]]; then
		err_exit "Failed to setup wait_for_ip.sh script on $ip_address"
	fi
}

set_default_route_dhcp_script() {
	ip_address=$1
	if [[ -z $ip_address ]]; then
		err_exit "No IP address provided to set_default_route_dhcp_script function"
	fi
	ssh -i $VM_SSH_KEY -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR root@$ip_address <<-'EOF'
		set -e
		echo "Disabling dhcpcd default gateway assignment..."
		echo 'nogateway' >> /etc/dhcpcd.conf
		echo "Setting up default route for DHCP..."
		cat <<'END_SCRIPT' > /etc/dhcpcd.exit-hook
#!/bin/bash
if [[ "$interface" == "enp7s0" ]] && [[ "$reason" == "BOUND" ]]; then
	# Add default route via *.5 for enp7s0
	ip_addr=$(ip -4 addr show "$interface" | grep -oP 'inet \K[\d.]+/\d+')
	if [[ -z "$ip_addr" ]]; then
	    logger -t dhcpcd "No IP address found for $interface"
	    exit 1
	fi
	ip_addr=${ip_addr%%/*} # Remove CIDR notation

	# Extract subnet and calculate .5 gateway
	subnet=$(echo "$ip_addr" | cut -d'.' -f1-3)
	gateway="$subnet.5"

	# Delete existing default route (if any)
	ip route del default dev "$interface" 2>/dev/null
	if ip route show | grep -q "default"; then
		ip route del default 2>/dev/null
	fi

	# Add new default route
	ip route add default via "$gateway" dev "$interface" proto dhcp src "$ip_addr" 2>/dev/null

	if [[ $? -eq 0 ]]; then
	    logger -t dhcpcd "Set default route to $gateway for $interface"
	else
	    logger -t dhcpcd "Failed to set default route to $gateway"
	    exit 1
	fi

	exit 0
elif [[ "$reason" == "BOUND" ]]; then
	# remove the default route if the interface is not enp7s0
	ip route del default dev "$interface" 2>/dev/null
	if [[ $? -eq 0 ]]; then
	    logger -t dhcpcd "Removed default route for $interface"
	else
	    logger -t dhcpcd "No default route to remove for $interface"
	fi
fi
END_SCRIPT
		chmod +x /etc/dhcpcd.exit-hook
		echo "restarting dhcpcd service..."
		systemctl restart dhcpcd
	EOF
	if [[ $? -ne 0 ]]; then
		err_exit "Failed to setup default route for DHCP on $ip_address"
	fi
}

# create user on minion host
create_user() {
	ip_address=$1
	if [[ -z $ip_address ]]; then
		err_exit "No IP address provided to create_user function"
	fi
	echo "Creating user $USER_NAME on $ip_address"
	ssh -i $VM_SSH_KEY -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR root@$ip_address <<EOF
		set -e
		if ! id "vta-user" &> /dev/null; then
			echo "Creating user $USER_NAME..."
			useradd -m -s /bin/bash -G docker $USER_NAME
			sed -i 's|^$USER_NAME:!|$USER_NAME:$USER_PASS|' /etc/shadow
		else
			echo "User $USER_NAME already exists."
		fi
EOF
	if [[ $? -ne 0 ]]; then
		err_exit "Failed to create user $USER_NAME on $ip_address"
	fi
}

ENVIRONMENT_FILE='TMUX_SESSION_NAME=test-dh'

SIMPLE_BASHRC='if [ -f /home/user/.env ]; then
  while read -r line; do
    if [[ $line =~ ^[a-zA-Z_]+[a-zA-Z0-9_]*=.* ]]; then
      export "$line"
    fi
  done < /home/user/.env
fi
export PS1="\[\e[1;32m\]\u\[\e[m\]@\[\e[1;34m\]\h\[\e[m\]:\[\e[1;33m\]\w\[\e[m\]\$ "
alias ll="ls -lA --color=auto"
PATH="/usr/local/go/bin:$HOME/bin:$HOME/.local/bin:$GOPATH/bin:$PATH"
tsv() {
	if [[ -z $TMUX_SESSION_NAME ]]; then
		echo "TMUX_SESSION_NAME is not set. Please set it before running this script"
		return
	fi
   if tmux has-session -t $TMUX_SESSION_NAME; then
		tmux -2 attach-session -t "$TMUX_SESSION_NAME"
	else
		echo "tmux session not found."
	fi
}
'

DEFUALT_TMUX_CONF='bind-key x send-prefix

set -g update-environment -r

bind | split-window -h
bind - split-window -v

set -g default-terminal "xterm-256color"
set-window-option -g xterm-keys on
set -g base-index 1
set-window-option -g pane-base-index 1

set-window-option -g mode-keys vi
bind-key -T copy-mode-vi "v" send -X begin-selection
bind-key -T copy-mode-vi "y" send -X copy-selection-and-cancel
bind-key -T copy-mode-vi "Y" send -X copy-pipe "wl-copy"
bind-key -T copy-mode-vi "B" send -X page-up
bind-key -T copy-mode-vi "F" send -X page-down
bind-key P paste-buffer

# reload config file (change file location to your tmux.conf you want to use)
bind r source-file ~/.tmux.conf

set -g status-keys vi
set -g mouse on
set -s escape-time 0
set -g history-limit 25000
bind C-b last-window
set-option -g allow-rename off
set-window-option -g window-status-current-style bg=red
set -g update-environment -r
setenv -g SSH_AUTH_SOCK $HOME/.ssh/.ssh_auth_sock
'

# setup user environment for vta-user.
setup_user() {
	ip_address=$1
	if [[ -z $ip_address ]]; then
		err_exit "No IP address provided to setup_bashrc function"
	fi
	ssh -i $VM_SSH_KEY -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR root@$ip_address <<-EOF
		set -e
		echo "Setting up environment file for vta-user..."
		echo '$ENVIRONMENT_FILE' > /home/$USER_NAME/.env
		chown $USER_NAME:$USER_NAME /home/$USER_NAME/.env
		echo "Setting up bashrc for vta-user..."
		echo '$SIMPLE_BASHRC' > /home/$USER_NAME/.bashrc
		chown $USER_NAME:$USER_NAME /home/$USER_NAME/.bashrc
		echo "Setting up tmux.conf for vta-user..."
		echo '$DEFUALT_TMUX_CONF' > /home/$USER_NAME/.tmux.conf
		chown $USER_NAME:$USER_NAME /home/$USER_NAME/.tmux.conf
	EOF
	if [[ $? -ne 0 ]]; then
		err_exit "Failed to setup bashrc and tmux.conf for $USER_NAME on $ip_address"
	fi
}

copy_dockerHost_bin() {
	ip_address=$1
	if [[ -z $ip_address ]]; then
		err_exit "No IP address provided to copy_dockerHost_bin function"
	fi
	scp -i $VM_SSH_KEY -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR $DOCKER_HOST_LOCAL_BIN root@$ip_address:/tmp/
	ssh -i $VM_SSH_KEY -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR root@$ip_address <<-EOF
		set -e
		mkdir -p $BIN_DIR
		chown -R $USER_NAME:$USER_NAME $BIN_DIR
		mv /tmp/dockerHost $BIN_DIR/
		chmod +x $BIN_DIR/dockerHost
	EOF
	if [[ $? -ne 0 ]]; then
		err_exit "Failed to copy dockerHost binary to $ip_address"
	fi
}

# setup kernel params for minions
set_kernel_params() {
	ip_address=$1
	if [[ -z $ip_address ]]; then
		err_exit "No IP address provided to set_kernel_params function"
	fi
	echo "Setting kernel parameters on $ip_address"

	ssh -i $VM_SSH_KEY -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR root@$ip_address /bin/bash <<-'EOF'
	set -e
	echo "net.ipv4.ip_local_port_range=20000 60000"> /etc/sysctl.d/99-network-perf.conf
	echo "net.ipv4.tcp_fin_timeout=1">> /etc/sysctl.d/99-network-perf.conf
	echo "net.ipv4.tcp_tw_reuse=1">> /etc/sysctl.d/99-network-perf.conf
	echo "net.netfilter.nf_conntrack_tcp_timeout_time_wait=2">> /etc/sysctl.d/99-network-perf.conf
	echo "net.netfilter.nf_conntrack_tcp_timeout_fin_wait=2">> /etc/sysctl.d/99-network-perf.conf

	sysctl -p /etc/sysctl.d/99-network-perf.conf

	echo "kernel.dmesg_restrict = 0" > /etc/sysctl.d/10-kernel-dmesg.conf
	sysctl -p /etc/sysctl.d/10-kernel-dmesg.conf

	echo "Completed setting kernel parameters. Thank you."
	EOF
	if [[ $? -ne 0 ]]; then
		err_exit "Failed to set kernel parameters on $endpoint"
	fi
}

TMUX_START_SCRIPT='#!/bin/bash
tmux -2 new-session -d -s $TMUX_SESSION_NAME -n "dockerHost" -c /SpectraLogic/bin "./dockerHost; /bin/bash" \;\
  	new-window -n "Test-1" \;\
	new-window -n "Admin" \;\
	split-window -h -t "Admin" "dmesg -wH; /bin/bash" \;\
	split-window -v -t "Admin" "htop -d 25; /bin/bash" \;\
	select-pane -L \;\
	move-window -s "Admin" -t "9"\;\
	select-window -t "dockerHost"
'

# systemd service file for starting vta-user	tmux session
DOCKERHOST_TMUX_SESSION_UNIT='[Unit]
Description=Starts tmux session for user
After=docker.service dhcpcd.service
Requires=docker.service dhcpcd.service

[Service]
Type=forking
User=##USER_NAME##
Group=##USER_NAME##
WorkingDirectory=/home/##USER_NAME##
EnvironmentFile=/home/##USER_NAME##/.env
ExecStart=/bin/bash -c "/usr/local/bin/wait_for_ip.sh && sleep 5 && /home/##USER_NAME##/start_dh_tmux.sh"
ExecStop=/usr/bin/tmux kill-session -t ${TMUX_SESSION_NAME}
Restart=on-failure
RestartSec=5
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
'

setup_dockerHost_service_files() {
	ip_address=$1
	if [[ -z $ip_address ]]; then
		err_exit "No IP address provided to setup_dockerHost function"
	fi
	ssh -i $VM_SSH_KEY -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR root@$ip_address <<-EOF
		set -e
		echo "Setting up start_dh_tmux.sh script..."
		echo '$TMUX_START_SCRIPT' > /home/$USER_NAME/start_dh_tmux.sh
		chown $USER_NAME:$USER_NAME /home/$USER_NAME/start_dh_tmux.sh
		chmod +x /home/$USER_NAME/start_dh_tmux.sh
		echo "Setting up dockerHost service..."
		echo '$DOCKERHOST_TMUX_SESSION_UNIT' | sed 's/##USER_NAME##/$USER_NAME/g' > /etc/systemd/system/dockerHost.service
		chmod 644 /etc/systemd/system/dockerHost.service
		systemctl daemon-reload
		systemctl enable dockerHost.service
		systemctl start dockerHost.service
	EOF
	if [[ $? -ne 0 ]]; then
		err_exit "Failed to setup dockerHost service on $ip_address"
	fi
}

#check if dockerHost binary is present
if [[ ! -f $DOCKER_HOST_LOCAL_BIN ]]; then
	err_exit "dockerHost binary not found at $DOCKER_HOST_LOCAL_BIN"
fi
ip_address=$1
if [[ -z $ip_address ]]; then
	err_exit "No IP address provided to setup.sh"
fi
check_docker $ip_address || err_exit "Failed to check or install Docker on $ip_address"
setup_wait_for_ip_script $ip_address || err_exit "Failed to setup wait_for_ip.sh script on $ip_address"
set_default_route_dhcp_script $ip_address || err_exit "Failed to setup default route for DHCP on $ip_address"
create_user $ip_address || err_exit "Failed to create user $USER_NAME on $ip_address"
setup_user $ip_address || err_exit "Failed to setup bashrc and tmux.conf for $USER_NAME on $ip_address"
copy_dockerHost_bin $ip_address || err_exit "Failed to copy dockerHost binary to $ip_address"
set_kernel_params $ip_address || err_exit "Failed to set kernel parameters on $ip_address"
setup_dockerHost_service_files $ip_address || err_exit "Failed to setup dockerHost service on $ip_address"
