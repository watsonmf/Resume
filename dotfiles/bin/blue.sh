#!/bin/bash

aeroplex=20:74:CF:9D:23:32
current_device=$aeroplex

err_exit() {
   printf "Error: %s\n" "${1-Unknown Error}" >&2
   exit ${2-1}
}

print_help() {
	echo "Improper usage. Start or stop"

}

start() {
	systemctl is-active --quiet bluetooth || sudo systemctl start bluetooth
	bluetoothctl power on
	bluetoothctl connect $current_device
}

mic() {
	pactl set-card-profile bluez_card."${current_device//:/_}" headset-head-unit-cvsd
}

audio() {
	pactl set-card-profile bluez_card."${current_device//:/_}" a2dp-sink-sbc_xq
}

stop() {
	bluetoothctl power off
}

option=$1
case $option in
	start)
		start
		;;
	mic)
		mic
		;;
	audio)
		audio
		;;
	stop)
		stop
		;;
	*)
		print_help
		err_exit "Unknown option: $option"
		;;
esac
