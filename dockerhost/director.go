package main

import (
	"fmt"

	"github.com/pkg/errors"
	envpb "github.com/watsonmf/Resume/api/proto/env"
	"github.com/watsonmf/Resume/pkg/docker"
	"go.uber.org/multierr"
)

type director struct {
	*minion
}

func newDirectorMinion(container *docker.Container, ports []int32) *director {
	return &director{
		minion: newMinion(container, ports),
	}
}

func (d *director) start() error {
	directorBin := "/director"
	startCmd := fmt.Sprintf("nohup %s -port %d >/director.out.log 2>&1 &", directorBin, d.ports[1])
	err := d.container.ExecCmd(startCmd, true)
	return errors.Wrap(err, "failed to start director")
}

func (d *director) cleanup() error {
	var multiErr error
	if err := d.minion.cleanup(); err != nil {
		logger.Warn("Failed to cleanup director minion: %v", err)
		multiErr = multierr.Append(multiErr, err)
	}
	return multiErr
}

func (d *director) toProto(address string) *envpb.DirectorInfo {
	return &envpb.DirectorInfo{
		Address:      address,
		SshPort:      d.ports[0],
		DirectorPort: d.ports[1],
		SystemUser: &envpb.Credentials{
			User: d.user,
			Pass: d.password,
		},
		Tag: d.container.GetTag(),
	}
}
