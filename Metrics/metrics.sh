#!/bin/sh
# Metrics collection script
# Author: Mike Watson

readonly metrics_dir=/tmp/metrics
mkdir -p $metrics_dir || err_exit "unable to create metrics directory" $?
readonly metrics_ticker_fifo=$metrics_dir/.fifo
readonly metrics_PID=$metrics_dir/.pid
readonly subprocess_PIDs=$metrics_dir/.sub_pid
readonly metrics_stdout=$metrics_dir/metrics.out
readonly metrics_out_file=$metrics_dir/metrics.csv

readonly OS=$(uname)

readonly DEFAULT_INTERVAL=30
INTERVAL=$DEFAULT_INTERVAL

metrics_list=
network_interface=
disk_device=

is_bsd() { [ $OS = 'FreeBSD' ]; }

check_reqs() {
	cmd_list="$@"
	for cmd in $cmd_list; do
		command -v $cmd 1>/dev/null 2>&1 || err_exit "$cmd required but not found." $?
	done
}

err_exit() {
   printf "Error: %s\n" "${1-Unknown Error}" >&2
   exit ${2-1}
}

bg_proc() {
	$@ &
	echo $! >> $subprocess_PIDs
}

print_help() {
	cat <<HELP
Usage: $0 [args] start|gather|stop

Args:

 -i|--interval   specify sampling interval greater than 5, Default=$DEFAULT_INTERVAL
 -o|--output     list of metrics to gather (cpu,network,iops...), Default is all
 -h|--help       print this help text

Examples:

  - $0 start                   - Starts collecting metrics with default settings.
  - $0 -i 10 -o cpu,mem start  - Starts collecting metrics for cpu and mem with a sampling interval of 10.
  - $0 gather                  - Dumps metrics gathered to STDOUT in csv format
  - $0 stop                    - Stops metrics collecting processes.
HELP
}

output() {
	read INPUT
	echo "$INPUT" >&3
}

is_included() {
	if [ ! -z $metrics_list ]; then
		echo $metrics_list | grep $name 1>/dev/null 2>&1 || exit 0
	fi
}

network_metrics() {
	name="network"
	is_included
	sent_file="$metrics_dir/$name"_sent.log
	received_file="$metrics_dir/$name"_received.log
	touch $sent_file
	touch $received_file

	fifo=$metrics_dir/network_$$.fifo
	mkfifo $fifo
	exec 3<>$fifo
	rm $fifo # fifo will still exist as file descriptor #3

	if is_bsd; then
		if [ -z $network_interface ]; then
			network_interface=$(ifconfig -g data)
			if [ -z $network_interface ]; then
				# bp sim path
				network_interface=$(route show default | grep interface | cut -d":" -f 2)
			fi
		fi
		get_netstat() {
			netstat -b -I $network_interface | awk '{ if ($3 ~ /Link/) { printf "%d %d\n", $8, $11 }}'
		}
	else
		if [ -z $network_interface ]; then
			network_interface=$(ip route | grep default | cut -d" " -f 5 | head -n1)
		fi
		get_netstat() {
			cat /proc/net/dev | awk -v interface=$network_interface '$0 ~ interface { printf "%d %d\n", $2, $10 }'
		}
	fi

	output_netstat() {
		awk -v input="$(get_netstat)" -v interval=$INTERVAL -v sent_file=$sent_file -v received_file=$received_file \
		  	'BEGIN {
				split(input,a," ")
				received = a[1];
				sent = a[2]
			}
			{
				new_received = $1
				new_sent = $2
				received_avg = (new_received - received) / interval
				sent_avg = (new_sent - sent) / interval
				printf "%d\n", received_avg/1024 >received_file
				printf "%d\n", sent_avg/1024 >sent_file
				fflush()
				received = new_received
				sent = new_sent
			}' <&3
	}

	bg_proc output_netstat

	while true; do
		cat <$metrics_ticker_fifo >/dev/null 2>&1
		get_netstat >&3
	done
}

iops_metrics() {
	name="iops"
	is_included
	out_file=$metrics_dir/$name.log
	touch $out_file
	exec 3>$out_file
	
	fifo=$metrics_dir/."$name"_"$$".fifo
	mkfifo $fifo
	exec 4<>$fifo
	rm $fifo # fifo will still exist as file descriptor #4

	iostat_interval=2

	if is_bsd; then
		if [ ! -z $disk_device ]; then
			disk_device=$(iostat | awk 'NR == 1 { print $2 }')
		fi
		iops() {
			iostat -K -d -w $iostat_interval $disk_device |
				awk ' NR > 3 {
					printf "xx: %s\n", $2
					fflush()
				}' >&4
		}
	else 
		if [ ! -z $disk_device ]; then
			disk_device=$(iostat | awk '/Device/ { readline; print $1 }')
		fi
		iops() {
			iostat -y -d $iostat_interval $disk_device |
				awk -v disk_device=$disk_device '{
					if (match($0, disk_device)) {
						printf "%s: %s\n", $1,$2
						fflush()
					}
				}' >&4
			}
	fi

	gather_iops() {
		awk 'BEGIN { sum = 0; i=0 } {
			if (match($0, /tick/)) {
				iops = sum / i
				i = 0
				sum = 0
				printf "%.1f\n", iops
			} else {
				sum += $2
				i++
			}
			fflush()
		}' <&4 >&3
	}

	bg_proc iops
	bg_proc gather_iops

	while true; do
		cat <$metrics_ticker_fifo >/dev/null 2>&1
		echo "tick" >&4
	done
}

cpu_metrics() {
	name="cpu"
	is_included
	out_file=$metrics_dir/$name.log
	touch $out_file
	exec 3>$out_file

	fifo=$metrics_dir/."$name"_"$$".fifo
	mkfifo $fifo
	exec 4<>$fifo
	rm $fifo # fifo will still exist as file descriptor #4

	cpu_interval=2

	if is_bsd; then
		cpu_monitor() {
			while true; do
			  	ps axo %cpu,pid
			  	echo "done"
			  	sleep $cpu_interval
		  	done | awk 'BEGIN { sum=0 } {
						if ($1 == "done") {
							printf "%.1f\n", sum
							fflush()
							sum=0
						} else {
							if ($2 != 11) {
								sum+=$1
							}
						}
					}' >&4
		}
	else
		cpu_monitor() {
			top -b -d$cpu_interval | awk 'BEGIN { sum=0 } {
				if ($1 !~/top|Tasks|%Cpu|MiB/) {
					if ($1 == "PID") {
						printf "%.1f\n", sum
						fflush()
						sum=0
					} else {
						sum+=$9
					}
				}
			}'	>&4
		}
	fi

	output_cpu() {
		awk 'BEGIN { sum = 0; i=0 } {
			if (match($0, /tick/)) {
				if ( i != 0 ) {
					avg_cpu = sum / i
				} else {
					avg_cpu = sum
				}
				i = 0
				sum = 0
				printf "%.1f\n", avg_cpu
			} else {
				sum += $1
				i++
			}
			fflush()
		}' <&4 >&3
	}

	bg_proc cpu_monitor
	bg_proc output_cpu

	while true; do
		cat <$metrics_ticker_fifo >/dev/null 2>&1
		echo "tick" >&4
	done
}

mem_metrics() {
	name="mem"
	is_included

	mem_used_file="$metrics_dir/$name"_MB_used.log
	touch $mem_used_file
	mem_free_file="$metrics_dir/$name"_MB_available.log
	touch $mem_free_file

	fifo=$metrics_dir/."$name"_"$$".fifo
	mkfifo $fifo
	exec 3<>$fifo
	rm $fifo # fifo will still exist as file descriptor #3

	mem_interval=2

	#output memory stats to fifo in format `used available`
	if is_bsd; then
		get_mem() {
			phys_mem=$(sysctl hw.physmem | cut -d' ' -f 2)
			vmstat -H -w $mem_interval | awk -v totalMem=$phys_mem 'BEGIN{totalMem=totalMem/1000} NR>3 { if ($1 ~ /[0-9]/) {printf "%d %d\n", totalMem-$5, $5; fflush() }}' >&3
		}
	else
		get_mem() {
			while true; do
				free -c 99999 -s $mem_interval |
					awk '{if (match($1, /Mem:/)) { printf "%d %d\n", $2 - $7, $7 } fflush() }' >&3
			done
		}
	fi

	gather_mem() {
		awk -v used_file=$mem_used_file -v free_file=$mem_free_file '
		BEGIN { used_sum=0; free_sum = 0; i=0 } {
			if (match($0, /tick/)) {
				avg_mem_used = (used_sum/1000) / i
				avg_mem_free = (free_sum/1000) / i
				i = 0
				used_sum = 0
				free_sum = 0
				printf "%d\n", avg_mem_used > used_file
				printf "%d\n", avg_mem_free > free_file
			} else {
				used_sum += $1
				free_sum += $2
				i++
			}
			fflush()
		}' <&3
	}

	bg_proc get_mem
	bg_proc gather_mem
	while true; do
		cat <$metrics_ticker_fifo >/dev/null 2>&1
		echo "tick" >&3
	done
}

mbuf_metrics() {
	name="mbuf"
	is_included
	if ! is_bsd; then
		exit 0
	fi

	mbuf_free_file="$metrics_dir/$name"_free.log
	touch $mbuf_free_file

	fifo=$metrics_dir/."$name"_"$$".fifo
	mkfifo $fifo
	exec 3<>$fifo
	rm $fifo # fifo will still exist as file descriptor #3

	get_mbuf_stats() {
		vmstat -z >&3
	}

	gather_mbuf() {
		awk -F ',' -v free_file=$mbuf_free_file '
		{if (match($1, /mbuf_cluster/)) {
			free = $4
			printf "%d\n", free > free_file
			fflush()
		}}' <&3
	}

	bg_proc gather_mbuf

	while true; do
		cat <$metrics_ticker_fifo >/dev/null 2>&1
		get_mbuf_stats
	done
}


sockstat_metrics() {
	name="sockets"
	is_included

	sockets_system_file="$metrics_dir/$name"_system.log
	touch $sockets_system_file

	get_sockstat_stats() {
		sockstat_result=$(sockstat)
		echo "$sockstat_result" | wc -l | xargs >> $sockets_system_file
	}

	while true; do
		cat <$metrics_ticker_fifo >/dev/null 2>&1
		get_sockstat_stats
	done
}

ticker() {
	name="time"
	out_file=$metrics_dir/$name.log
	touch $out_file
	exec 3>$out_file
	sleep 3  # wait for all metrics to start

	while true; do
		if [ -p $metrics_ticker_fifo ]; then
			date +%Y%m%d%H%M%S | output
			echo "continue" >$metrics_ticker_fifo
		else
			stop
			err_exit "$metrics_ticker_fifo is not a fifo"
		fi
		sleep $INTERVAL
	done
}

start() {
	if [ -p $metrics_ticker_fifo ]; then
		err_exit "metrics is already running"
	fi
	if [ -f $metrics_PID ]; then
		err_exit "metrics pid file already exists"
	fi

	exec 1>$metrics_stdout
	exec 2>&1
	trap "" HUP
	
	bg_proc __start 
	echo $! >> $subprocess_PIDs
}

__start() {
	mkfifo $metrics_ticker_fifo || err_exit "Failed to make $metrics_ticker_fifo fifo" $?
	touch $metrics_PID
	echo $$ > $metrics_PID

	rm $metrics_dir/*.log
	# if metrics_out_file exists, roll it over to a new file
	if [ -f $metrics_out_file ]; then
	for i in {9..1}; do
		if [ -f $metrics_out_file.$i ]; then
			mv $metrics_out_file.$i $metrics_out_file.$((i+1))
		fi
	done
	mv $metrics_out_file $metrics_out_file.1
	fi

	if is_bsd; then
		bg_proc mbuf_metrics
	fi

	bg_proc cpu_metrics
	bg_proc mem_metrics
	bg_proc iops_metrics
	bg_proc network_metrics
	bg_proc sockstat_metrics
	bg_proc gather
	bg_proc ticker 
	
	while true; do sleep 9999; done
}

stop() {
	kill_group() {
		pid_list=$(ps axo pid,ppid | grep $1) 
		sub_procs=$(echo "$pid_list" | awk -v PID="$1" '{ if ($2 == PID) print $1}')
		for proc in $sub_procs; do
			kill_group $proc
		done
		
		if is_bsd; then
			kill -s TERM $1 >/dev/null 2>&1
		else
			kill -KILL $1 >/dev/null 2>&1
		fi
	}

	echo "Stopping all processes"

	ppid=$(cat $metrics_PID)
	for pid in $(cat $subprocess_PIDs | sort -r); do
		kill_group $pid
	done
	if is_bsd; then
		kill -s TERM -$ppid >/dev/null 2>&1
		kill -s TERM $ppid >/dev/null 2>&1
	else
		kill -KILL -$ppid >/dev/null 2>&1
		kill -KILL $ppid >/dev/null 2>&1
	fi
	rm -rf $metrics_ticker_fifo
	rm -rf $metrics_PID
	rm -rf $subprocess_PIDs
}

gather() {
	sleep 1
	gather_interval=4
	files=$(ls $metrics_dir/*.log)
	header=$(echo $files | sed -e 's#'"$metrics_dir"'/##g; s/.log//g' | tr ' ' ',')
	echo $header > $metrics_out_file

	gather_metrics() {
		line=$(for file in $files; do
			printf '%s,' $(tail -n 1 $file)
		done)
		echo $line | sed -e 's/,$//' >> $metrics_out_file
	}

	while true; do
		cat <$metrics_ticker_fifo >/dev/null 2>&1
		sleep $gather_interval
		gather_metrics
	done
}

check_reqs ps awk iostat
if is_bsd; then
	check_reqs netstat vmstat ifconfig route cut
else
	check_reqs free ip top
fi

while [ $# -gt 0 ]; do
	key="$1"

	if ! expr -- $key : '-*' >/dev/null 2>&1 ; then
		break;
	fi
	case $key in
		-h|--help)
			print_help
			exit
			;;
		-o|--output)
			metrics_list=$2
			shift
			shift
			;;
		-i|--interval)
			INTERVAL=$2
			if [ $INTERVAL -lt 5 ]; then err_exit "Interval must be 5 or greater"; fi
			shift
			shift
			;;
		*)    # unknown option
			print_help
			err_exit "Unknown argument: $key"
			;;
	esac
done

option=$1
case $option in
	start)
		start
		;;
	stop)
		stop
		;;
	gather)
		if [ ! -f $metrics_out_file ]; then
			err_exit "No metrics to gather"
		fi
		cat $metrics_out_file
		;;
	*)
		print_help
		err_exit "Unknown option: $option"
		;;
esac

exit 0
