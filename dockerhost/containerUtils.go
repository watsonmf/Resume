package main

import (
	"fmt"

	"github.com/pkg/errors"

	"github.com/watsonmf/Resume/pkg/docker"
)

func (dh *DockerHost) buildContainer(suffix, image, tag string) (*docker.Container, error) {
	var success bool
	newClientContainerOpts := &docker.ContainerOpts{
		Name:        fmt.Sprintf("%s-%s", dh.hostName, suffix),
		Tag:         tag,
		Image:       image,
		NetworkMode: "host",
	}

	newContainer, err := dh.dockerEnv.NewContainer(newClientContainerOpts)
	if err != nil {
		return nil, errors.Wrap(err, "Unable to create container")
	}
	defer func() {
		if !success {
			if newContainer.IsRunning() {
				err := newContainer.Stop()
				if err != nil {
					logger.Error(fmt.Sprintf("unable to stop container in defer: %v", err))
				}
			}
			err := newContainer.Remove(false)
			if err != nil {
				logger.Warn(fmt.Sprintf("unable to remove container in defer: %v", err))
				err := newContainer.Remove(true)
				if err != nil {
					logger.Error(fmt.Sprintf("unable to force remove container in defer: %v", err))
				}
			}
		}
	}()
	if err := newContainer.Run(); err != nil {
		return nil, errors.Wrap(err, "Unable to run container")
	}

	success = true
	return newContainer, nil
}
