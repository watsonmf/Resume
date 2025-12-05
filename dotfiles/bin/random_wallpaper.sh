#!/bin/bash

WALLPAPER_DIR="$HOME/.local/wallpapers/flowers"
WALLPAPERS=($(find $WALLPAPER_DIR -type f -name '*.png' -print | sort))
WALLPAPER_COUNT=${#WALLPAPERS[@]}

get_random() {
	echo $(($(od -td -v -An -N1 /dev/urandom) % $1))
}

echo "${WALLPAPERS[$(get_random $WALLPAPER_COUNT)]}"
