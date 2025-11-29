# Setting up SR-IOV Docker VMs on ArchLinux

## NOTE
* This document is a work in progress and needs a bit more work.
* The scripts in this directory need to be linked together to automate the whole process.
* If this is not done and I haven't updated this script, please yell at me. - Watson

## Prerequisites
* This requires that you have a install of archlinux running on a host with Mellanox ConnectX 5 NIC installed
* SR-IOV needs to be enabled in the BIOS

## Enable IOMMU in kernel
* Edit GRUB_CMDLINE_LINUX_DEFAULT in `/etc/default/grub` to include "intel_iommu=on iommu=pt"
* Rebuild Grub config
```
sudo grub-mkconfig -o /boot/grub/grub.cfg
```
* For systemd bootloader, edit the kernel command line in `/boot/loader/entries/<*KERNEL_VERSION*>.conf` to include "intel_iommu=on iommu=pt"
* Reboot

## Use automated script
* At this point the system is configured enough so that the automated script found in /scripts/sriovDockerHost can be used to finish the config. 
* Copy over the sriovDockerHost directory from `vail-test-automation/scripts` to the archlinux VM Host
```
# from the vail-test-automation repo
scp -r ./scripts/sriovDockerHost <HOST_IP_ADDRESS>:
```
* Confirm directory structure
```
sriovDockerHost/
├── build.sh 
├── common.sh
└── setup.sh
```
* Run `./build.sh init` to install the required packages and configure the system for SR-IOV
* Run `./build.sh` with vm options to build a VM.
```
	./build.sh -n "vta-dh0-0" -m 8 -c 4 -i enp65s0f0np0 -v 0 -l 406
	# repeat for vta-dh0-1, vta-dh0-2, etc.
	# Use -h for help
```
* Run `./setup.sh $IP_ADDRESS` to configure the VM with the correct network settings. This will also install docker and the required packages.
* VM should be up and running with dockerHost binary installed.
* Confirm by sshing into the VM with the vta-user account and running `tsv` to attach to the dockerHost tmux session.
* DockerHost should be running and listening.

## Get VM SRIOV IP address
* From inside the dockerHost tmux session on the VM, switch to the Admin pane by pressing `ctrl+b` then `9`
* Find the ip address for the virtual function device
```
	ip addr show enp7s0
```
* This is the SRIOV ip address for accessing the dockerHost from the director.

## Manual Setup -- Maybe somewhat out of date
## Install and configure libvirt
```
	sudo pacman -S libvirt qemu-system-x86 qemu-img virt-install whois dnsmasq iptables
	sudo systemctl start libvirtd.service
	sudo systemctl enable libvirtd.service
```

## Installing Mellanox Tools
```
	cd /tmp
	git clone https://aur.archlinux.org/mstflint.git
	cd mstflint
	makepkg -si
	## Install required dependencies and wait for package to compile
```

## Configure Mellanox ConnectX 5 card for SR-IOV
* Run the following to get the PCI address of the physical functions (interfaces) of your ConnectX nic:
```
	lspci | grep Mellanox
```
* Check if SR-IOV is enabled in the in the firmware.
```
	mstconfig -d <device pci> q | grep SRIOV_EN
```
* Enable SR-IOV:
```
	mstconfig –d <device pci> s SRIOV_EN=True
```
* Configure the needed number of VFs.
```
	mstconfig –d <device pci> s NUM_OF_VFS=16
```
* Reboot

## Activate SR-IOV Virtual Functions
Note: this needs to be done every time the system is rebooted
```
	# As root, set the number of virtual functions for each device. The folder name rocep130s0f0, is the normal decimal version of
	# the pci address. This assumes 82:00:0.
	echo 12 > /sys/class/infiniband/rocep130s0f0/device/sriov_numvfs
	# Do this for all the devices you want to use.
```
Confirm the setting by running `lspci | grep Mellanox`. There should be 4 or 8 virtual functions.


## Setup VMs
* Copy the sriovDockerHost directory from `vail-test-automation/scripts` to the archlinux VM Host
```
	scp -r ./scripts/sriovDockerHost <HOST_IP_ADDRESS>:
```

* Confirm directory structure
```
sriovDockerHost/
├── build.sh 
├── common.sh
└── setup.sh
```

* Run `./build.sh` with vm options to build a VM.
```
	./build.sh -n "dh0-0" -m 8 -c 4 -i enp65s0f0np0 -v 0 -l 406
	# repeat for dh0-1, dh0-2, etc.
	# Use -h for help
```
* Run `./setup.sh $IP_ADDRESS` to configure the VM with the correct network settings. This will also install docker and the required packages.
* VM should be up and running with dockerHost binary installed.
* Confirm by sshing into the VM with the vta-user account and running `tsv` to attach to the dockerHost tmux session.
* DockerHost should be running and listening.

* List VM IP addresses -- Note: this is the internal IP address, not accessible from outside host machine
```
	sudo virsh net-dhcp-leases default
	# VMs can be accessed with ssh root@<IP_Address>
```

# Outdated
## Below steps are no longer required with the new build.sh and setup.sh scripts
## Setup SRIOV PCI Passthrough on VMs
This needs to be done for each of the VMs

* Get list of virtual function PCI Addresses
```
	lspci | grep Mellanox
	# lspci will report BUS:SLOT:FUNCTION
	# Use this for the next steps
```
* Edit the VM XML definition with `virsh edit <vm_name>`. Find the following block:
```
    <interface type='bridge'>
		...
    </interface>
```
* Immediately after this block paste the following lines:
```
    <interface type='hostdev' managed='yes'>
      <mac address='52:54:00:6d:90:02'/>
      <source>
        <address type='pci' domain='0x0000' bus='0x82' slot='0x00' function='0x2'/>
      </source>
      <address type='pci' domain='0x0000' bus='0x07' slot='0x00' function='0x0'/>
    </interface>
```
* Edit the pasted content to set the bus, slot, and function for the SOURCE.
* Change the last two digits of the mac address to match the function. This will prevent MAC Address collisions.
* 'wq' to save and exit
* Completely restart VM
```
	virsh destroy <vm_name>
	virsh start <vm_name>
```

## Activate Virtual Function in VM
* ssh into the vm as root
* Confirm that the VM is visible as enp7s0 using `ip link`
* enable interface and set dhcp
```
	ip link set enp7s0 up
	dhclient enp7s0
```
* Set routing rules for internal network
```
	ip route add 10.4.0.0/16 dev enp7s0
```

## Get IP address for starting director
* From inside the dockerhost VM, find the ip address for the virtual function device
```
	ip addr show enp7s0
```
* Write this down, it will be used when you start the director

## Install docker on VMs
* Make sure you're still in the sriovDockerHost folder you copied over to the VM Host.
* Run the install_docker.sh script for the vms you just created.
```
	./install_docker.sh root@192.168.122.xx root@192.168.122.xx root@192.168.122.xx
```
* The install_docker.sh script can take multiple arguments for a list of IP addresses.
* Note: install_docker.sh is only compatible with Debian VMs.
