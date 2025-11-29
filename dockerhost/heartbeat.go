package main

import (
	"fmt"
	"time"
)

const (
	heartbeatInterval    = 2 * time.Hour
	timeoutInterval      = 2 * heartbeatInterval
	timeoutCheckInterval = heartbeatInterval
)

func (dh *DockerHost) heartbeatLoop() {
	for {
		select {
		case <-dh.processContext.Done():
			return
		case <-time.After(heartbeatInterval):
			dh.environments.Range(func(id string, env *environment) bool {
				if time.Since(env.getLastHeartbeat()) > timeoutInterval {
					logger.Warn(fmt.Sprintf("Director %s has timed out", id))
					//TODO: Fix this up and figure out how the heartbeat should work.
					// go func() {
					// 	if _, err := dh.Disconnect(context.Background(), &envpb.DisconnectDHReq{EnvID: id}); err != nil {
					// 		logger.Error("Failed to disconnect director", logging.Fields{"Error": err})
					// 	}
					// }()
				}
				return true
			})
		}
	}
}
