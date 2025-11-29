package docker

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/go-connections/nat"
	"github.com/jhoonb/archivex"
	"github.com/pkg/errors"
)

// ContainerOpts is a docker container
type ContainerOpts struct {
	Name        string
	Tag         string
	Image       string
	TCPPortMap  map[int]int
	UDPPortMap  map[int]int
	SysctlMap   map[string]string
	NetworkMode string
	Env         map[string]string
	Cmd         []string
}

// Container comment
type Container struct {
	opts *ContainerOpts
	host *Environment
	id   string
	name string
	tag  string
}

// NewContainer creates a new container
func (e *Environment) NewContainer(opts *ContainerOpts) (*Container, error) {
	containerConfig := &container.Config{Image: opts.Image, ExposedPorts: nat.PortSet{}}
	hostConfig := &container.HostConfig{
		PortBindings: nat.PortMap{},
		Sysctls:      opts.SysctlMap,
	}
	if opts.NetworkMode != "" {
		hostConfig.NetworkMode = container.NetworkMode(opts.NetworkMode)
	}
	networkConfig := &network.NetworkingConfig{}

	// Set environment variables
	for env, variable := range opts.Env {
		containerConfig.Env = append(containerConfig.Env, fmt.Sprintf("%s=%s", env, variable))
	}

	// Set port mappings for container
	for containerPort, hostPort := range opts.TCPPortMap {
		optsPort, err := nat.NewPort("tcp", strconv.Itoa(containerPort))
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get new TCP port")
		}
		containerConfig.ExposedPorts[optsPort] = struct{}{}
		hostConfig.PortBindings[optsPort] = []nat.PortBinding{{HostIP: "0.0.0.0", HostPort: strconv.Itoa(hostPort)}}
	}
	for containerPort, hostPort := range opts.UDPPortMap {
		optsPort, err := nat.NewPort("udp", strconv.Itoa(containerPort))
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get new UDP port")
		}
		hostConfig.PortBindings[optsPort] = []nat.PortBinding{{HostIP: "0.0.0.0", HostPort: strconv.Itoa(hostPort)}}
	}

	containerConfig.Cmd = opts.Cmd

	cont, err := e.client.ContainerCreate(context.Background(), containerConfig, hostConfig, networkConfig, nil, opts.Name)
	if err != nil {
		return nil, errors.Wrapf(err, "Failed to create container")
	}

	return &Container{opts: opts, host: e, id: cont.ID, name: opts.Name, tag: opts.Tag}, nil
}

// GetName returns the name of the container
func (c *Container) GetName() string {
	return c.name
}

// GetTag returns the tag of the container
func (c *Container) GetTag() string {
	return c.tag
}

// Run runs a container
func (c *Container) Run() error {
	err := c.host.client.ContainerStart(context.Background(), c.id, container.StartOptions{})
	if err != nil {
		return errors.Wrapf(err, "failed to run container %s", c.opts.Name)
	}
	return nil
}

// Stop stops a container
func (c *Container) Stop() error {
	err := c.host.client.ContainerStop(context.Background(), c.opts.Name, container.StopOptions{})
	if err != nil {
		return errors.Wrap(err, "failed to stop container")
	}
	return nil
}

// Remove removes a container
func (c *Container) Remove(force bool) error {
	err := c.host.client.ContainerRemove(context.Background(), c.opts.Name, container.RemoveOptions{})
	if err != nil {
		return errors.Wrapf(err, "failed to remove container with force=%t", force)
	}
	return nil
}

// IsRunning returns true when container is present and running and false in all other cases.
func (c *Container) IsRunning() bool {
	resp, err := c.host.client.ContainerInspect(context.Background(), c.opts.Name)
	if err == nil {
		if resp.State != nil {
			return resp.State.Running
		}
	}
	return false
}

// GetPortMap return the mapping of host to container ports
func (c *Container) GetPortMap() (nat.PortMap, error) {
	resp, err := c.host.client.ContainerInspect(context.Background(), c.opts.Name)
	if err != nil {
		return nil, errors.Wrap(err, "failed on ContainerInspect call")
	}
	return resp.NetworkSettings.Ports, nil
}

// CopyIn copies a file or directory to the specified destination.
func (c *Container) CopyIn(path string, dstDir string) error {
	tmpDir, err := os.MkdirTemp(os.TempDir(), "docker-")
	if err != nil {
		return errors.Wrap(err, "CopyIn failed to create a temporary directory")
	}
	tar := new(archivex.TarFile)
	if err := tar.Create(tmpDir + "/copyIn.tar"); err != nil {
		return errors.Wrap(err, "failed to create tar")
	}
	info, err := os.Stat(path)
	if err != nil {
		return errors.Wrapf(err, "failed to get information on path %s", path)
	}
	if info.IsDir() {
		if err := tar.AddAll(path, false); err != nil {
			return errors.Wrapf(err, "failed to add all files %s", path)
		}
	} else {
		f, err := os.Open(path)
		if err != nil {
			return errors.Wrapf(err, "CopyIn failed to open path %s", path)
		}
		if err := tar.Add(info.Name(), f, info); err != nil {
			return errors.Wrapf(err, "failed to add file %s to tar", info.Name())
		}
		if err := f.Close(); err != nil {
			return errors.Wrapf(err, "failed to close file %s", path)
		}
	}
	if err := tar.Close(); err != nil {
		return errors.Wrapf(err, "failed to close tar")
	}

	copyInTar, err := os.Open(tmpDir + "/copyIn.tar")
	if err != nil {
		return errors.Wrap(err, "CopyIn failed to open temporary tar")
	}

	err = c.ExecCmd("mkdir -p "+dstDir, false)
	if err != nil {
		return errors.Wrap(err, "CopyIn failed to exec mkdir command")
	}
	err = c.host.client.CopyToContainer(context.Background(), c.id, dstDir, copyInTar, container.CopyToContainerOptions{AllowOverwriteDirWithFile: false})
	if err != nil {
		if closeErr := copyInTar.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to close Tar after failure to copy: %v\n", closeErr)
		}
		return errors.Wrap(err, "CopyIn failed to copy in tar")
	}

	if err := os.RemoveAll(tmpDir); err != nil {
		return errors.Wrap(err, "failed to remove temp dir")
	}

	return nil
}

// ExecCmd runs a command in the container and waits for it to complete
func (c *Container) ExecCmd(cmd string, ignoreErrors bool) error {
	errorCheck := "set -e;"

	if ignoreErrors {
		errorCheck = ""
	}

	redirectCmd := fmt.Sprintf("( %s %s ) 1>/tmp/execStdout 2>/tmp/execStderr", errorCheck, cmd)
	execCmd := []string{"/bin/sh", "-c", redirectCmd}
	execProcessID, err := c.host.client.ContainerExecCreate(context.Background(), c.opts.Name, container.ExecOptions{AttachStderr: true, Cmd: execCmd})
	if err != nil {
		return errors.Wrap(err, "unable to create exec process")
	}
	err = c.host.client.ContainerExecStart(context.Background(), execProcessID.ID, container.ExecStartOptions{Detach: true})
	if err != nil {
		return errors.Wrap(err, "unable to start exec process")
	}
	for {
		res, err := c.host.client.ContainerExecInspect(context.Background(), execProcessID.ID)
		if err != nil {
			return errors.Wrap(err, "unable to inspect exec process")
		}
		if !res.Running {
			if res.ExitCode != 0 {
				return fmt.Errorf("ExecCmd returned non-zero exit code: %d", res.ExitCode)
			} else {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}

	return nil
}
