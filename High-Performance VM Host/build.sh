#!/bin/bash

. ./common.sh

LIBVIRT_QCOW2_DIR=/var/lib/libvirt/images
VM_DIR=/srv/vm
PACMAN_CACHE_DIR=$VM_DIR/pacman-cache
VM_SSH_DIR=$VM_DIR/ssh
VM_SSH_KEY=$VM_SSH_DIR/id_ed25519
VM_SSH_PUB_KEY=

SRIOV_NUMVFS=12

PACKAGE_LIST="dhcpcd grub openssh parted tmux vim curl wget bash-completion sudo docker docker-buildx ldns htop"

vm_name="archlinux-test"
vm_memory_gb=4
vm_storage_gb=32
vm_vcpu=2	

interface_name=
vf_number=
vlan_id=

err_exit() {
	printf "Error: %s\n" "${1-Unknown Error}" >&2
	exit ${2-1}
}

check_reqs() {
	if [[ $EUID -ne 0 ]]; then
		if ! id -Gn | grep -w "libvirt" | grep -wq "docker"; then
			err_exit "This script must be run as root or user must be part of libvirt && docker groups."
		fi
	fi
	if [[ -z $interface_name ]]; then
		err_exit "Network interface name is not specified. $(basename $0) -i <interface_name>"
	elif [[ -z $vf_number ]]; then
		err_exit "Virtual function number is not specified. $(basename $0) -v <vf_number>"
	fi
	if [[ -z $vlan_id ]]; then
		err_exit "VLAN ID is not specified. $(basename $0) -l <vlan_id>"
	fi
	if ! ip link show "$interface_name" | grep -wq "vf $vf_number"; then
		err_exit "vf $vf_number is not available on interface $interface_name."
	fi

	if [[ ! -d $VM_SSH_DIR ]]; then
		err_exit "Directory $VM_SSH_DIR does not exist."
	fi
	if [[ ! -d $PACMAN_CACHE_DIR ]]; then
		err_exit "Directory $PACMAN_CACHE_DIR does not exist."
	fi

	VM_SSH_PUB_KEY=$(cat $VM_SSH_KEY.pub) || err_exit "Failed to read SSH public key $VM_SSH_KEY.pub."
	if [[ -z $VM_SSH_PUB_KEY ]]; then
		err_exit "SSH public key $VM_SSH_KEY.pub is empty."
	fi

	cmd_list="docker qemu-img virt-install virsh sha256sum xmlstarlet"

	for cmd in $cmd_list; do
		command -v $cmd &>/dev/null || err_exit "$cmd required but not found." $?
	done

	docker stats --no-stream &>/dev/null || err_exit "docker daemon is not running" $?
}

init() {
	if [[ $EUID -ne 0 ]]; then
		err_exit "init must be run as root."
	fi
	if [[ -f /etc/arch-release ]]; then
		echo "Arch Linux detected."
	else
		err_exit "This script is only for Arch Linux."
	fi
	require_reboot=
	cmdline=$(cat /proc/cmdline)
	if [[ $cmdline =~ "iommu=pt" ]] || [[ $cmdline =~ "intel_iommu=on" ]]; then
		echo "IOMMU is already enabled."
	else
		err_exit "IOMMU is not enabled. Please enable IOMMU by adding intel_iommu=on iommu=pt to your kernel command line."
	fi
	required_packages="libvirt qemu-system-x86 qemu-img virt-install git whois dnsmasq iptables bridge-utils docker docker-buildx"
	if pacman -Qq $required_packages &>/dev/null; then
		echo "Required packages are already installed."
	else
		echo "Installing required packages: $required_packages"
		pacman -S --noconfirm $required_packages || err_exit "Failed to install required packages."
	fi
	if ! systemctl is-active --quiet libvirtd; then
		echo "Starting libvirtd service..."
		systemctl start libvirtd || err_exit "Failed to start libvirtd service."
		systemctl enable libvirtd || err_exit "Failed to enable libvirtd service."
	fi
	if ! systemctl is-active --quiet docker; then
		echo "Starting docker service..."
		systemctl start docker || err_exit "Failed to start docker service."
		systemctl enable docker || err_exit "Failed to enable docker service."
	fi
	required_commands="virsh lspci"
	for cmd in $required_commands; do
		command -v $cmd &>/dev/null || err_exit "$cmd required but not found." $?
	done
	
	if ! command -v mstconfig &>/dev/null; then
		echo "mstflint is not installed. Please install mstconfig."
		echo "Would you like to install mstflint now? (y/n)"
		read -r answer
		if [[ $answer == "y" ]]; then
			if ! command -v git &>/dev/null; then
				err_exit "git is not installed. Please install git."
			fi
			cd /tmp || err_exit "Failed to change directory to /tmp."
			git clone https://aur.archlinux.org/mstflint.git || err_exit "Failed to clone mstflint repository."
			chmod 777 -R mstflint || err_exit "Failed to change permissions of mstflint."
			cd mstflint || err_exit "Failed to change directory to mstflint."
			runuser -u nobody makepkg || err_exit "Failed to install mstflint."
			pacman -U --noconfirm mstflint*.pkg.tar.zst || err_exit "Failed to install mstflint."
			if ! command -v mstconfig &>/dev/null; then
				err_exit "mstflint is still not installed. Something went wrong." 
			fi
		else
			err_exit "Cannot continue without mstflint. Please install mstflint."
		fi	
	fi
	mellanoxDevs=$(lspci | grep Mellanox | grep -v "Virtual Function" | cut -d' ' -f1)
	if [[ -z $mellanoxDevs ]]; then
		err_exit "No Mellanox devices found. Please check your system."
	fi
	for dev in $mellanoxDevs; do
		status=$(mstconfig -d 0000:$dev query SRIOV_EN | grep 'SRIOV_EN') || err_exit "Failed to query SR-IOV enable status for device $dev."
		if [[ $status =~ "True(1)" ]]; then
			echo "SR-IOV is already enabled for device $dev."
		else
			echo "Enabling SR-IOV for device $dev..."
			mstconfig -d 0000:$dev -y set SRIOV_EN=1 || err_exit "Failed to enable SR-IOV for device $dev."
			echo "SR-IOV enabled for device $dev."
			require_reboot=true
		fi
		status=$(mstconfig -d 0000:$dev query NUM_OF_VFS | grep 'NUM_OF_VFS') || err_exit "Failed to query number of VFs for device $dev."
		if [[ $status =~ "16" ]]; then
			echo "SR-IOV is already set to 16 VFs for device $dev."
		else
			echo "Setting SR-IOV to 16 VFs for device $dev..."
			mstconfig -d 0000:$dev -y set NUM_OF_VFS=16 || err_exit "Failed to set SR-IOV to 16 VFs for device $dev."
			echo "SR-IOV set to 16 VFs for device $dev."
			require_reboot=true
		fi
	done
	if [[ $require_reboot == true ]]; then
		echo "Reboot required to apply changes. Please reboot your system and run this script again."
		exit 0
	fi
	if [[ ! -d $VM_DIR ]]; then
		mkdir -p $VM_DIR || err_exit "Failed to create directory $VM_DIR."
		chown root:libvirt $VM_DIR || err_exit "Failed to change ownership of $VM_DIR."
	fi
	if [[ ! -d $PACMAN_CACHE_DIR ]]; then
		mkdir -p $PACMAN_CACHE_DIR || err_exit "Failed to create directory $PACMAN_CACHE_DIR."
		chown root:libvirt $PACMAN_CACHE_DIR || err_exit "Failed to change ownership of $PACMAN_CACHE_DIR."
	fi
	if [[ ! -d $VM_SSH_DIR ]]; then
		mkdir -p $VM_SSH_DIR || err_exit "Failed to create directory $VM_SSH_DIR."
		chown root:libvirt $VM_SSH_DIR || err_exit "Failed to change ownership of $VM_SSH_DIR."
	fi
	if [[ ! -f $VM_SSH_KEY ]]; then
		ssh-keygen -t ed25519 -f $VM_SSH_KEY -N "" -q || err_exit "Failed to generate SSH key $VM_SSH_KEY."
	fi
	chown -R root:libvirt $VM_SSH_DIR || err_exit "Failed to change ownership of $VM_SSH_DIR."
	chmod 750 $VM_SSH_DIR || err_exit "Failed to change permissions of $VM_SSH_DIR."
	chmod 640 $VM_SSH_KEY || err_exit "Failed to change permissions of $VM_SSH_KEY."
	chmod 644 $VM_SSH_KEY.pub || err_exit "Failed to change permissions of $VM_SSH_KEY.pub."

	#setup tmpfiles.d rule for starting sriov virtual functions
	tmpfiles_conf=/etc/tmpfiles.d/sriov.conf
	> $tmpfiles_conf
	for dev in $(ls -L /sys/class/infiniband/ | grep -v v[0-9] | sed 's|/$||'); do
		if [[ ! -d /sys/class/infiniband/$dev ]]; then
			echo "Device $dev does not exist." >&2
			continue
		fi
		if [[ ! -f /sys/class/infiniband/$dev/device/sriov_numvfs ]]; then
			echo "Device $dev does not support SR-IOV." >&2
			continue
		fi
		infinibandDev=$(readlink /sys/class/infiniband/$dev | sed 's|.*/devices/\(.*\)/.*/.*$|\1|');
		echo "w /sys/devices/$infinibandDev/sriov_numvfs - - - - $SRIOV_NUMVFS" >> $tmpfiles_conf;
		echo $SRIOV_NUMVFS > /sys/devices/$infinibandDev/sriov_numvfs || err_exit "Failed to set SR-IOV to $SRIOV_NUMVFS for device $dev."
	done
	if [[ ! -f $tmpfiles_conf ]]; then
		err_exit "Failed to create tmpfiles.d rule $tmpfiles_conf."
	fi
	if cat $tmpfiles_conf | grep -q "w /sys/devices"; then
		echo "SR-IOV tmpfiles.d rule created successfully."
	else
		err_exit "Failed to create SR-IOV tmpfiles.d rule."
	fi
	virsh_net_default=$(virsh net-info default) || err_exit "Failed to get default network info."
	if echo "${virsh_net_default}" | grep -q '^Active:\s*yes'; then
		echo "Default network is active."
	else
		echo "Default network is not active. Starting default network..."
		virsh net-start default || err_exit "Failed to start default network."
	fi
	if echo "${virsh_net_default}" | grep -q "^Autostart:\s*yes"; then
		echo "Default network is set to autostart."
	else
		echo "Setting default network to autostart..."
		virsh net-autostart default || err_exit "Failed to set default network to autostart."
	fi
}

# build_image builds the Arch Linux image using Docker.
# Arguments:
# $1: Image name (e.g., "archlinux-test")
# Returns: None
build_image() {
	image_name=$1
	workdir=/workdir
	arch_raw=$workdir/$image_name.raw

	time_zone=US/Mountain

	if [[ -z $image_name ]]; then
		err_exit "Image name is not specified."
	fi
	if [[ -z $VM_SSH_PUB_KEY ]]; then
		err_exit "SSH public key is not specified."
	fi

	docker run --privileged \
		-e "ARCH_RAW=$arch_raw" \
		-e "WORKDIR=$workdir" \
		-e "TIME_ZONE=$time_zone" \
		-e "PACKAGE_LIST=$PACKAGE_LIST" \
		-e "IMAGE_NAME=$image_name" \
		-e "PUBLIC_KEY=$VM_SSH_PUB_KEY" \
		-e "STORAGE_GB=$vm_storage_gb" \
		-v $PACMAN_CACHE_DIR:/var/cache/pacman \
		-v /dev:/dev -v $LIBVIRT_QCOW2_DIR:/export \
		-i archlinux:latest \
		/bin/bash -s <<'END_DOCKER_RUN'
#!/bin/bash	
set -e
arch_mnt='/mnt/arch'
output_qcow2=/export/$IMAGE_NAME.qcow2
mkdir -p $WORKDIR
mkdir -p $arch_mnt

pacman -Syu --noconfirm
pacman -Syu --noconfirm arch-install-scripts parted qemu-img

dd if=/dev/zero of=$ARCH_RAW bs=1M count=2048
loop=$(losetup --show -f -P $ARCH_RAW)
parted $loop mklabel msdos
parted -a optimal $loop mkpart primary 0% 100%
parted $loop set 1 boot on
loopp=${loop}p1
mkfs.ext4 $loopp
mount $loopp $arch_mnt

# Set Mirror list
cat > /etc/pacman.d/mirrorlist <<'EOF'
Server = https://mirror.arizona.edu/archlinux/$repo/os/$arch
Server = https://mirrors.ocf.berkeley.edu/archlinux/$repo/os/$arch
Server = https://mirrors.mit.edu/archlinux/$repo/os/$arch
Server = https://mirrors.kernel.org/archlinux/$repo/os/$arch
EOF

pacstrap -c $arch_mnt base linux-lts
cp /etc/pacman.conf $arch_mnt/etc/pacman.conf
mkdir -p $arch_mnt/var/cache/pacman/
mount --bind /var/cache/pacman/ $arch_mnt/var/cache/pacman/

echo "Entering arch-chroot"
arch-chroot $arch_mnt /bin/bash <<-END_CHROOT
	set -e
	# Standard Archlinux Setup
	ln -sf /usr/share/zoneinfo/$TIME_ZONE /etc/localtime
	hwclock --systohc
	echo en_US.UTF-8 UTF-8 >> /etc/locale.gen
	locale-gen
	echo LANG=en_US.UTF-8 > /etc/locale.conf
	echo $IMAGE_NAME > /etc/hostname
	echo "127.0.0.1 localhost" > /etc/hosts
	echo "::1 localhost" >> /etc/hosts
	echo "127.0.1.1 $IMAGE_NAME" >> /etc/hosts

	# init pacman keyring
	pacman-key --init
	pacman-key --populate archlinux

	#install default packages
	pacman -Sy --noconfirm archlinux-keyring
	pacman -S --noconfirm $PACKAGE_LIST

	# enable required services
	systemctl enable dhcpcd
	systemctl enable sshd
	systemctl enable systemd-timesyncd

	# enable sudo for wheel group
	sed -i 's/#\\s*%wheel\\s*ALL=(ALL:ALL)\\s*ALL/%wheel ALL=(ALL:ALL) ALL/' /etc/sudoers

	# add ssh key
	mkdir -p /root/.ssh
	echo '$PUBLIC_KEY' > /root/.ssh/authorized_keys

	# Setup Grub
	grub-install --target=i386-pc $loop

	# Edit default Grub Config
	# This enables serial console on ttyS0 during boot.
	echo 'Editing default grub config'
	sed -i 's/^GRUB_TIMEOUT=.*\$/GRUB_TIMEOUT=2/;s/^\\(GRUB_CMDLINE_LINUX=".*\\)"\$/\\1 console=tty0 console=ttyS0,115200n8"/;/GRUB_TERMINAL/d;/GRUB_SERIAL_COMMAND/d' /etc/default/grub
	echo 'GRUB_TERMINAL=serial' >> /etc/default/grub
	echo 'GRUB_SERIAL_COMMAND="serial --unit=0 --speed=115200"' >> /etc/default/grub

	# uncomment hostname from /etc/dhcpcd.conf
	sed -i 's/#hostname/hostname/' /etc/dhcpcd.conf

	echo 'Making grub.cfg'
	grub-mkconfig -o /boot/grub/grub.cfg
END_CHROOT
if [[ $? -ne 0 ]]; then echo "Failed to run arch-chroot." >&2 && exit 1; fi

echo "Finished with arch-chroot. Resizing image"

umount $arch_mnt/var/cache/pacman
umount $arch_mnt
losetup -d $loop

qemu-img convert -f raw -O qcow2 $ARCH_RAW $output_qcow2
qemu-img resize $output_qcow2 ${STORAGE_GB}G
END_DOCKER_RUN
if [[ $? -ne 0 ]]; then
		err_exit "Failed to build image $image_name."
	fi
}

# get_vf_pci_address gets the PCI address of a virtual function.
# Arguments:
# $1: Network interface name (e.g., enp65s0f0np0)
# $2: Virtual function number (e.g., 0)
# Returns the PCI address in the format "0000:00:00.0"
get_vf_pci_address() {
	interface=$1
	vf_number=$2
	sysfs_net=/sys/class/net

	# check if interface is valid
	if [[ -z "$interface" ]]; then
		err_exit "Network interface is not specified."
	fi
	if [[ -z $vf_number ]]; then
		err_exit "Virtual function number is not specified."
	fi

	# check if network interface and virtual function exists
	if [[ ! -d "$sysfs_net/$interface" ]]; then
		err_exit "Network interface $interface does not exist."
	fi
	if [[ ! -d "$sysfs_net/$interface/device/virtfn$vf_number" ]]; then
		err_exit "Virtual function $vf_number does not exist for interface $interface."
	fi

	virtfn_pci=$(readlink "$sysfs_net/$interface/device/virtfn$vf_number" | sed 's#^.*/##')

	#verify if virtfn_pci is valid with regex 0000:00:00.0[0]
	if [[ ! $virtfn_pci =~ ^[0-9a-fA-F]{4}:[0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-9]*$ ]]; then
		err_exit "Invalid PCI address format: $virtfn_pci"
	fi

	echo -n "$virtfn_pci"
}

get_virsh_xml() {
	memory_mb=$((vm_memory_gb * 1024))
	virt-install \
		--virt-type=kvm \
		--name="$vm_name" \
		--vcpus="$vm_vcpu" \
		--ram="$memory_mb" \
		--disk path=$LIBVIRT_QCOW2_DIR/$vm_name.qcow2,bus=virtio \
		--connect='qemu:///system' \
		--network bridge=virbr0 \
		--graphics=none \
		--os-variant=archlinux \
		--import \
		--print-xml > /tmp/$vm_name.xml

	if [[ $? -ne 0 ]]; then
		err_exit "Failed to get virsh XML for $vm_name."
	fi
	if [[ ! -f /tmp/$vm_name.xml ]]; then
		err_exit "Failed to create XML file for $vm_name."
	fi

	echo -n "/tmp/$vm_name.xml"
}


# get_mac_prefix gets the MAC prefix based on the machine-id.
# Returns the MAC prefix in the format "52:54:00".
# The first 6 characters of the sha256 hash of the machine-id are used.
# The second bit of the first octet is set to 1 to signify a locally administered address.
get_mac_prefix() {
	# Use the first 6 characters of the sha256 hash of the machine-id as the mac prefix.
	machine_id=$(cat /etc/machine-id)
	if [[ -z "$machine_id" ]]; then
		err_exit "Failed to get machine-id."
	fi
	hash=$(echo -n "$machine_id" | sha256sum | cut -c 1-6)

	# Convert the first 2 characters of the hash to hex and set the second bit to 1. This signifies a locally administered address.
	octet1_raw="${hash:0:2}"
	octet1=$(printf "%02x" $(( 0x$octet1_raw | 0x02 )))
	if [[ -z "$octet1" ]]; then
		err_exit "Failed to convert hash to hex."
	fi

	echo -n "$octet1:${hash:2:2}:${hash:4:2}"
}

# add_hostdev_to_xml adds a hostdev interface to the libvirt XML file.
# Arguments:
# $1: XML file path
# $2: MAC prefix (e.g., "52:54:00")
# $3: Virtual function PCI address (e.g., "0000:00:00.0")
# $4: VLAN ID (e.g., "405")
# Returns: None
add_hostdev_to_xml() {
	xml_file=$1
	mac_prefix=$2
	vf_pci_address=$3
	vlan_tag=$4

	if [[ -z "$xml_file" || -z "$mac_prefix" || -z "$vf_pci_address" || -z "$vlan_tag" ]]; then
		err_exit "Missing arguments for add_hostdev_to_xml. Usage: add_hostdev_to_xml <xml_file> <mac_prefix> <vf_pci_address> <vlan_tag>"
	fi
	if [[ ! -f "$xml_file" ]]; then
		err_exit "XML file $xml_file does not exist."
	fi

	# Extract the PCI address components
	vf_domain=$(echo "$vf_pci_address" | cut -d ":" -f 1)
	vf_bus=$(echo "$vf_pci_address" | cut -d ":" -f 2)
	vf_slot=$(echo "$vf_pci_address" | cut -d ":" -f 3 | cut -d "." -f 1)
	vf_func=$(echo "$vf_pci_address" | cut -d "." -f 2)

	mac_suffix=$(printf "%02x:%02x:%02x" "$(( 0x$vf_bus ))" "$(( 0x$vf_slot ))" "$(( 0x$vf_func ))")
	mac="$mac_prefix:$mac_suffix"

	# Check if the MAC address is valid
	if [[ ! $mac =~ ^([0-9a-fA-F]{2}[:-]){5}([0-9a-fA-F]{2})$ ]]; then
		err_exit "Invalid MAC address format: $mac"
	fi

	# Update XML with xmlstarlet
	xmlstarlet ed -L \
		-s /domain/devices -t elem -n interfaceTMP -v "" \
		-i //interfaceTMP -t attr -n "type" -v "hostdev" \
		-i //interfaceTMP -t attr -n "managed" -v "yes" \
		-s //interfaceTMP -t elem -n "mac" -v "" \
		-i //interfaceTMP/mac -t attr -n "address" -v "$mac" \
		-s //interfaceTMP -t elem -n "driver" -v "" \
		-i //interfaceTMP/driver -t attr -n "name" -v "vfio" \
		-s //interfaceTMP -t elem -n "source" -v "" \
		-s //interfaceTMP/source -t elem -n "address" -v "" \
		-i //interfaceTMP/source/address -t attr -n "type" -v "pci" \
		-i //interfaceTMP/source/address -t attr -n "domain" -v "0x$vf_domain" \
		-i //interfaceTMP/source/address -t attr -n "bus" -v "0x$vf_bus" \
		-i //interfaceTMP/source/address -t attr -n "slot" -v "0x$vf_slot" \
		-i //interfaceTMP/source/address -t attr -n "function" -v "0x$vf_func" \
		-s //interfaceTMP -t elem -n "alias" -v "" \
		-i //interfaceTMP/alias -t attr -n "name" -v "hostdev0" \
		-s //interfaceTMP -t elem -n "address" -v "" \
		-i //interfaceTMP/address -t attr -n "type" -v "pci" \
		-i //interfaceTMP/address -t attr -n "domain" -v "0x0000" \
		-i //interfaceTMP/address -t attr -n "bus" -v "0x07" \
		-i //interfaceTMP/address -t attr -n "slot" -v "0x00" \
		-i //interfaceTMP/address -t attr -n "function" -v "0x0" \
		-s //interfaceTMP -t elem -n "vlan" -v "" \
		-s //interfaceTMP/vlan -t elem -n "tag" -v "" \
		-i //interfaceTMP/vlan/tag -t attr -n "id" -v "$vlan_tag" \
		-r //interfaceTMP -v "interface" \
		"$xml_file" || err_exit "Failed to update XML file $xml_file with hostdev information."
}

# resize_vm_partion resizes the VM partition to use the entire disk space.
# Arguments:
# $1: IP address of the VM
# Returns: None
resize_vm_partion() {
	ip_address=$1

	ssh -i $VM_SSH_KEY -o StrictHostKeyChecking=no root@$ip_address <<END_SSH
echo "rm 1
yes
ignore
mkpart primary ext4 1MiB 100%
set 1 boot on
quit" | parted /dev/vda ---pretend-input-tty || (echo "Failed to run parted." >&2 && exit 1)

resize2fs /dev/vda1 || (echo "Failed to resize filesystem." >&2 && exit 1)

# reinstall grub just to be sure
grub-install --target=i386-pc /dev/vda || (echo "Failed to install grub." >&2 && exit 1)

nohup sh -c 'sleep 2 && shutdown -r now' >/dev/null 2>&1 &
END_SSH
	if [[ $? -ne 0 ]]; then
		err_exit "Failed to resize VM partition."
	fi
	echo "VM partition resized successfully. Waiting for reboot..."
	sleep 5

	for i in {1..20}; do
		if [[ $((i % 5)) == 0 ]]; then
			echo "waiting for VM to reboot..."
		fi
		if ssh -i $VM_SSH_KEY -o StrictHostKeyChecking=no root@$ip_address "exit" >/dev/null 2>&1; then
			echo "VM rebooted successfully."
			break
		fi
		sleep 2
	done
}

print_help() {
	echo "Usage:"
	echo "$(basename $0) [-n NAME] [-m MEM_GB] [-s SIZE_GB] [-c NUM_CPU] [-i INTERFACE] [-v VF_NUMBER] [-l VLAN_NUMBER] [-f (no-confirm)] [-h]"
	echo
	echo "Use '$(basename $0) init' to initialize local system"
}

parse_args() {
	while getopts 'n:m:s:c:i:v:l:fh' opt; do
		case "$opt" in
			n)
				vm_name="$OPTARG"
				if ! [[ $vm_name =~ ^[-a-zA-Z0-9]+$ ]]; then
					err_exit "Invalid VM hostname. Only alphanumeric characters and dashes are allowed."
				fi
				;;
			m)
				vm_memory_gb="$OPTARG"
				if ! [[ $vm_memory_gb =~ ^[0-9]+$ ]]; then
					err_exit "Invalid memory size. Must be a positive integer."
				fi
				;;
			s)
				vm_storage_gb="$OPTARG"
				if ! [[ $vm_storage_gb =~ ^[0-9]+$ ]]; then
					err_exit "Invalid storage size. Must be a positive integer."
				fi
				;;
			c)
				vm_vcpu="$OPTARG"
				if ! [[ $vm_vcpu =~ ^[0-9]+$ ]]; then
					err_exit "Invalid number of vCPUs. Must be a positive integer."
				fi
				;;
			i)
				interface_name="$OPTARG"
				if ! ip link show "$interface_name" &>/dev/null; then
					err_exit "Network interface $interface_name does not exist."
				fi
				;;
			v)
				vf_number="$OPTARG"
				if ! [[ $vf_number =~ ^[0-9]+$ ]]; then
					err_exit "Invalid virtual function number. Must be a positive integer."
				fi
				;;
			l)
				vlan_id="$OPTARG"
				if ! [[ $vlan_id =~ ^[0-9]+$ ]]; then
					err_exit "Invalid VLAN ID. Must be a positive integer."
				fi
				;;
			f)
				force="true"
				;;
			h)
				echo "Script to auto-generate a VM based on Debian Bookworm"
				print_help
				exit 0
				;;
			:)
				echo -e "option requires an argument."
				print_help
				exit 1
				;;
			?)
				echo -e "Invalid command option."
				print_help
				exit 1
				;;
			esac
		done
	shift "$(($OPTIND -1))"
}

if [[ $1 == "init" ]]; then
	init
	echo "Local system initialized."
	exit 0
fi

parse_args "$@"

# Main script execution
check_reqs || err_exit "Failed to check requirements."

echo -e "Setting up ArchLinux VM with the following options:\nName: $vm_name\nMemory: $vm_memory_gb GB\nStorage: $vm_storage_gb GB\nVCPUs: $vm_vcpu\nInterface: $interface_name\nVF Number: $vf_number\nVLAN ID: $vlan_id\n"
if [[ -z $force ]]; then
	echo "Is this correct? (y/n)"
	read -r answer
	if [[ $answer != "y" ]]; then
		echo "Exiting."
		exit 0
	fi
fi

if does_vm_exist "$vm_name"; then
	err_exit "VM $vm_name already exists. Please remove it first."
fi

build_image "$vm_name" || err_exit "Failed to build image $vm_name."

echo "Image $vm_name built successfully."

vm_xml=$(get_virsh_xml) || err_exit "Failed to get virsh XML."
vf_pci_address=$(get_vf_pci_address "$interface_name" "$vf_number") || err_exit "Failed to get VF PCI address."
mac_prefix=$(get_mac_prefix) || err_exit "Failed to get MAC prefix."
add_hostdev_to_xml "$vm_xml" "$mac_prefix" "$vf_pci_address" $vlan_id || err_exit "Failed to add hostdev to XML."

virsh -c qemu:///system define "$vm_xml" || err_exit "Failed to define VM with virsh."
echo "VM $vm_name defined successfully."

# Start the VM
virsh -c qemu:///system start "$vm_name"  || err_exit "Failed to start VM $vm_name."

vm_ip=$(get_vm_ip "$vm_name") || err_exit "Failed to get VM IP address."
echo "VM $vm_name started successfully. IP address: $vm_ip"

# Resize the VM partition
resize_vm_partion "$vm_ip" || err_exit "Failed to resize VM partition."

# set VM autostart
virsh -c qemu:///system autostart "$vm_name" || err_exit "Failed to set VM $vm_name to autostart."
