#!/bin/bash

# is_vm_running checks if a VM with the given name is currently running.
# Arguments:
# $1: The name of the VM to check.
# Returns 0 if the VM is running, 1 if it is not.
is_vm_running() {
	vm_name=$1
	# Check if the VM is running
	if virsh -c qemu:///system list --state-running | grep -q "\s$vm_name\s"; then
		return 0
	else
		return 1
	fi
}

# does_vm_exist checks if a VM with the given name exists.
# Arguments:
# $1: The name of the VM to check.
# Returns 0 if the VM exists, 1 if it does not.
does_vm_exist() {
	vm_name=$1
	# Check if the VM exists
	if virsh -c qemu:///system list --all | grep -q "\s$vm_name\s"; then
		return 0
	else
		return 1
	fi
}

# get_vm_ip checks the virsh network leases for the given VM name and returns the IP address.
# Arguments:
#  $1: The name of the VM to check.
#  Returns the IP address of the VM if found, or an error message if not.
get_vm_ip() {
	vm_name=$1

	#wait for vm to have IP
	for i in {1..30}; do
		if [[ $((i % 5)) == 0 ]]; then
			echo "waiting for VM $vm_name to get IP..." >&2
		fi
		IP=$(virsh -c qemu:///system net-dhcp-leases default | awk -v vm_name="$vm_name" '$0 ~ vm_name {sub("/24", "", $5); print $5}')
		if [[ -n "$IP" ]]; then
			echo -n "$IP"
			return 0
		fi
		sleep 2
	done
	if [[ -z "$IP" ]]; then
		echo "Error: Failed to get IP for VM $vm_name" >&2
		return 1
	fi
}
