package main

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/bastjan/netstat"
	sysctl "github.com/lorenzosaino/go-sysctl"
)

const (
	minPort             = 1024
	maxPort             = 65535
	localPortRangeRegex = `(\d+)\s+(\d+)`
)

type portRequest struct {
	numPorts int
	response chan []int32
}

type portManager struct {
	usedPorts    map[int32]bool
	minLocalPort int32
	maxLocalPort int32
	index        int32
}

var (
	portRequestChan chan portRequest = make(chan portRequest, 100)
	portReleaseChan chan []int32     = make(chan []int32, 100)
)

func startPortManager() {
	pm := &portManager{
		usedPorts: make(map[int32]bool),
		index:     minPort,
	}
	localPortRange, err := sysctl.Get("net.ipv4.ip_local_port_range")
	if err != nil {
		panic(fmt.Sprintf("Error getting local port range: %s", err))
	}
	portRange := regexp.MustCompile(localPortRangeRegex).FindStringSubmatch(localPortRange)
	minLocalPort, err := strconv.Atoi(portRange[1])
	if err != nil {
		panic(fmt.Sprintf("Error parsing min local port: %s", err))
	}
	pm.minLocalPort = int32(minLocalPort)
	maxLocalPort, err := strconv.Atoi(portRange[2])
	if err != nil {
		panic(fmt.Sprintf("Error parsing max local port: %s", err))
	}
	pm.maxLocalPort = int32(maxLocalPort)
	go pm.run()
}

func (pm *portManager) run() {
	for {
		select {
		case req := <-portRequestChan:
			ports := pm.getPorts(req.numPorts)
			for _, port := range ports {
				pm.usedPorts[port] = true
			}
			req.response <- ports
		case ports := <-portReleaseChan:
			for _, port := range ports {
				delete(pm.usedPorts, port)
			}
		}
	}
}

func (pm *portManager) getPorts(numPorts int) []int32 {
	ports := make([]int32, numPorts)
	cycles := 0
	for i := 0; i < numPorts; i++ {
		for {
			if pm.index >= pm.minLocalPort && pm.index <= pm.maxLocalPort {
				pm.index = pm.maxLocalPort + 1
			}
			if pm.index > maxPort {
				pm.index = minPort
				cycles++
				if cycles > 1 {
					// Don't wait for more than 2 cycles. Return what we have which will cause error return.
					return ports
				}
			}
			if !pm.usedPorts[pm.index] && !isPortInUse(int(pm.index)) {
				ports[i] = pm.index
				pm.index++
				break
			}
			pm.index++
		}
	}
	return ports
}

func isPortInUse(port int) bool {
	connections, err := netstat.TCP.Connections()
	if err != nil {
		return true
	}
	for _, conn := range connections {
		if conn.Port == port {
			return true
		}
	}
	return false
}
