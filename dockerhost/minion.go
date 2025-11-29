package main

import (
	"fmt"

	"github.com/pkg/errors"
	"go.uber.org/multierr"

	envpb "github.com/watsonmf/Resume/api/proto/env"
	"github.com/watsonmf/Resume/pkg/docker"
)

type container interface {
	initialize() error
	setAuthorizedKeys(authorizedKeys string) error
	start() error
	cleanup() error
	getName() string
}

type minion struct {
	container *docker.Container
	ports     []int32
	user      string
	password  string
}

type datagenMinion struct {
	*minion
}

type valkeyMinion struct {
	*minion
}

func newMinion(container *docker.Container, ports []int32) *minion {
	return &minion{
		container: container,
		ports:     ports,
	}
}

func newDatagenMinion(container *docker.Container, ports []int32) *datagenMinion {
	return &datagenMinion{
		minion: newMinion(container, ports),
	}
}

func (m *minion) getName() string {
	return m.container.GetName()
}

func (m *minion) initialize() error {
	// sed command to replace the default ssh port with the new port
	cmd := fmt.Sprintf(`sed -i 's/^#\?Port\s*[0-9]*/Port %d/' /etc/ssh/sshd_config`, m.ports[0])
	if err := m.container.ExecCmd(cmd, false); err != nil {
		return errors.Wrap(err, "failed to set ssh port")
	}
	// TODO: Make decision on whether or not to support ssh into containers
	return nil
}

func (m *minion) setAuthorizedKeys(authorizedKeys string) error {
	if authorizedKeys == "" {
		return nil
	}
	if err := m.container.ExecCmd("mkdir -p /root/.ssh", false); err != nil {
		return errors.Wrap(err, "failed to create .ssh directory")
	}
	if err := m.container.ExecCmd("echo \""+authorizedKeys+"\" > /root/.ssh/authorized_keys", false); err != nil {
		return errors.Wrap(err, "failed to set authorized keys")
	}
	return nil
}

func (m *minion) start() error {
	return nil
}

func (m *minion) cleanup() error {
	var retErr error
	if m.container.IsRunning() {
		logger.Debug(fmt.Sprintf("Stopping container %s", m.container.GetName()))
		if err := m.container.Stop(); err != nil {
			retErr = multierr.Append(retErr, errors.Wrap(err, "failed to stop container"))
		}
	} else {
		logger.Debug(fmt.Sprintf("Container %s is not running, skipping stop", m.container.GetName()))
	}
	portReleaseChan <- m.ports
	if err := m.container.Remove(false); err != nil {
		logger.Debug(fmt.Sprintf("Failed to remove container %s", m.container.GetName()), err)
		if err := m.container.Remove(true); err != nil {
			logger.Debug(fmt.Sprintf("Failed to force remove container %s", m.container.GetName()), err)
			retErr = multierr.Append(errors.Wrap(err, "failed to remove container"), retErr)
		}
	}
	return retErr
}

func (d *datagenMinion) start() error {
	datagenMinionBin := "/datagenminion"
	startCmd := fmt.Sprintf("nohup %s -port %d >/datagenminion.out.log 2>&1 &", datagenMinionBin, d.ports[1])
	err := d.container.ExecCmd(startCmd, true)
	return errors.Wrap(err, "failed to start datagenminion")
}

func (d *datagenMinion) toProto(address string) *envpb.DatagenMinion {
	return &envpb.DatagenMinion{
		Address:       address,
		SshPort:       d.ports[0],
		Ds3MinionPort: d.ports[1],
		Credentials: &envpb.Credentials{
			User: d.user,
			Pass: d.password,
		},
		Tag: d.container.GetTag(),
	}
}
