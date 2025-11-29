# Metrics Collector
This was a particularly fun project to work on. The constraints were to build a metrics collector using only shell scripting and
standard Unix utilities. It also had to be compatible with both Linux and FreeBSD systems.

## Design
The metrics collector use FIFOs (named pipes) to facilitate inter-process communication between the data collection processes and
the main collector process. The collector spawns multiple background processes to gather different types of metrics. To minimize
process creation, each background process uses a long-running awk script to parse the needed data from the system files and
commands. Everything is gathered and dumped to a single csv file for easy consumption.
