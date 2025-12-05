#!/bin/bash

fileMatcher="*"

for arg in $@; do
	case $arg in
		-f)
			NO_CONFIRM=1
			shift
			;;
		-s)
			shift
			search_string=$1
			shift
			;;
		-r)
			shift
			replace_string=$1
			shift
			;;
		-m)
			shift
			fileMatcher=$1
			shift
			;;
		-h|--help)
			echo "Usage: $0 -s <search_string> -r <replace_string>"
			echo "Options:"
			echo "  -s <search_string>    The string to search for"
			echo "  -r <replace_string>   The string to replace with"
			echo "  -m <fileMatcher>        The file matcher to use (default: *)"
			echo "  -f                    Force replace without confirmation"
			echo "  -h, --help            Show this help message"
			exit 0
			;;
	esac
done

vimReplaceString="%s/$search_string/$replace_string/g"
# if NO_CONFIRM is not set to 1 then add confirmation "c" to the end of the vim command
if [ -z "$NO_CONFIRM" ]; then
	vimReplaceString="%s/$search_string/$replace_string/gc"
fi

echo "Will run the following command in vim: $vimReplaceString for all files matching $fileMatcher"
echo "Press enter to continue or ctrl+c to cancel"
read
# Check if search_string and replace_string are set
if [ -z "$search_string" ] || [ -z "$replace_string" ]; then
  echo "Error: search_string and replace_string must be provided."
  exit 1
fi

fileList=$(find . -type f )
for file in $fileList; do
	echo "Checking $file"
  if grep -q "$search_string" "$file"; then
    # If the string is found, open the file in vim and execute the replace command
    vim +"$vimReplaceString" +"wq" -u NONE "$file"
    echo "Replaced '$search_string' with '$replace_string' in $file"
  fi
done
