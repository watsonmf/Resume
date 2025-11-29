package docker

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/docker/cli/cli/connhelper"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
	"github.com/jhoonb/archivex"
	"github.com/pkg/errors"
)

var instanceMap map[string]*Environment = make(map[string]*Environment)

// Environment is the Docker environment on this host
type Environment struct {
	client *client.Client
}

// NewLocalEnvironment builds a new Docker environment connection to the local host. The local host must have Docker installed.
func NewLocalEnvironment() (*Environment, error) {
	if _, ok := instanceMap["local"]; !ok {
		newClient, err := client.NewEnvClient()
		if err != nil {
			return nil, errors.Wrap(err, "error recieved while building local docker client")
		}
		instanceMap["local"] = &Environment{
			client: newClient,
		}
	}

	return instanceMap["local"], nil
}

// NewRemoteEnvironment builds a new Docker environment connection to a remote host. SSH access is required and the remote host must have Docker installed and must be listed in $HOME/.ssh/known_hosts.
func NewRemoteEnvironment(user, ipAddress string, port int) (*Environment, error) {
	uri := fmt.Sprintf("ssh://%s@%s:%d", user, ipAddress, port)

	if _, ok := instanceMap[uri]; !ok {
		helper, err := connhelper.GetConnectionHelper(uri)
		if err != nil {
			return nil, errors.Wrapf(err, "Failed to get docker connection helper")
		}
		httpClient := &http.Client{
			Transport: &http.Transport{
				DialContext: helper.Dialer,
			},
		}
		newClient, err := client.NewClientWithOpts(client.WithHost(uri), client.WithHTTPClient(httpClient))
		if err != nil {
			return nil, errors.Wrapf(err, "Failed to build docker client")
		}
		instanceMap[uri] = &Environment{
			client: newClient,
		}
	}

	return instanceMap[uri], nil
}

func (e *Environment) IsImageLocal(imageName string) (bool, error) {
	imageList, err := e.client.ImageList(context.Background(), image.ListOptions{})
	if err != nil {
		return false, errors.Wrap(err, "failed to list images")
	}
	for _, image := range imageList {
		for _, tag := range image.RepoTags {
			if tag == imageName {
				return true, nil
			}
		}
	}
	return false, nil
}

// // ListImages lists all images in the Docker environment.
// func (e *Environment) ListImages() {
// 	imageList, err := e.client.ImageList(context.Background(), image.ListOptions{ContainerCount: true})
// 	if err != nil {
// 		panic(errors.Wrap(err, "failed to list images"))
// 	}
// 	pretty.Println(imageList)
// }

// // ListContainers lists all containers in the Docker environment.
// func (e *Environment) ListContainers() {
// 	containerList, err := e.client.ContainerList(context.Background(), container.ListOptions{})
// 	if err != nil {
// 		panic(errors.Wrap(err, "failed to list containers"))
// 	}
// 	pretty.Println(containerList)
// }

// GetImageContainerMap returns a map of images to containers.
func (e *Environment) GetImageContainerMap() (map[string][]string, error) {
	imageContainerMap := make(map[string][]string)
	imageList, err := e.client.ImageList(context.Background(), image.ListOptions{})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list images")
	}
	containerList, err := e.client.ContainerList(context.Background(), container.ListOptions{All: true})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list containers")
	}
	for _, image := range imageList {
		for _, tag := range image.RepoTags {
			imageContainerMap[tag] = []string{}
		}
	}
	for _, container := range containerList {
		for _, name := range container.Names {
			imageContainerMap[container.Image] = append(imageContainerMap[container.Image], name)
		}
	}
	return imageContainerMap, nil
}

// RemoveImage removes a Docker image from the Docker environment.
func (e *Environment) RemoveImage(imageName string) error {
	_, err := e.client.ImageRemove(context.Background(), imageName, image.RemoveOptions{})
	if err != nil {
		return errors.Wrap(err, "failed to remove image")
	}
	return nil
}

// PullImage pulls a Docker image from a registry.
func (e *Environment) PullImage(imageName string) error {
	resp, err := e.client.ImagePull(context.Background(), imageName, image.PullOptions{})
	if err != nil {
		return errors.Wrap(err, "failed to pull image")
	}
	defer resp.Close()
	scanner := bufio.NewScanner(resp)
	for scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return errors.Wrap(err, "failed to scan response")
		}
		line := scanner.Text()
		if strings.Contains(line, "\"errorDetail\"") || strings.Contains(line, "\"error\"") {
			return errors.New(fmt.Sprintf("error pulling image: %s", scanner.Text()))
		}
	}
	return nil
}

// BuildSimpleImage builds a Docker image from a dockerfile string.
func (e *Environment) BuildSimpleImage(dockerFile string, imageTag string) error {
	dockerContext, err := buildDockerContext(dockerFile, nil)
	if err != nil {
		return errors.Wrap(err, "failed to build docker context")
	}

	resp, err := e.client.ImageBuild(
		context.Background(),
		dockerContext,
		types.ImageBuildOptions{
			Tags:       []string{imageTag},
			Dockerfile: "Dockerfile",
			PullParent: true,
		})
	if err != nil {
		if closeErr := dockerContext.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to close docker context: %v\n", closeErr)
		}
		return errors.Wrap(err, "unable to build image")
	}

	// TODO: (VAIL-6356) We need to read through the body looking for errors.
	_, err = io.ReadAll(resp.Body)
	if err != nil {
		return errors.Wrap(err, "unable to read response")
	}

	if err := resp.Body.Close(); err != nil {
		return errors.Wrap(err, "failed to close message body")
	}

	return nil
}

func buildDockerContext(dockerFile string, assets []string) (*os.File, error) {
	tmpDir, err := os.MkdirTemp(os.TempDir(), "docker-")
	if err != nil {
		return nil, errors.Wrap(err, "unable to create temporary directory")
	}
	tar := new(archivex.TarFile)
	if err := tar.Create(tmpDir + "/dockerContext.tar"); err != nil {
		return nil, errors.Wrap(err, "failed to create tar")
	}
	if err := tar.Add("Dockerfile", strings.NewReader(dockerFile), nil); err != nil {
		return nil, errors.Wrap(err, "failed to add Dockerfile to tar")
	}
	if err := tar.Close(); err != nil {
		return nil, errors.Wrap(err, "failed to close tar file")
	}

	dockerBuildContext, err := os.Open(tmpDir + "/dockerContext.tar")
	if err != nil {
		return nil, errors.Wrap(err, "failed to open dockerContext tar file")
	}

	// os.RemoveAll removes the temporary directory and tar file from the filesystem.
	// Data will remain as long as there is a file pointer open.
	if err := os.RemoveAll(tmpDir); err != nil {
		return nil, errors.Wrap(err, "failed to remove temp directory")
	}

	return dockerBuildContext, nil
}
