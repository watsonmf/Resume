package main

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/pkg/errors"
	"google.golang.org/grpc"

	envpb "github.com/watsonmf/Resume/api/proto/env"
	"github.com/watsonmf/Resume/internal/consts"
	"github.com/watsonmf/Resume/pkg/docker"
	"github.com/watsonmf/Resume/pkg/fdlogger"
	"github.com/watsonmf/Resume/pkg/syncmap"
)

type containerType int

const (
	portsPerClient = 5

	defaultTag = "latest"

	datagenType containerType = iota
	valkeyType
	directorType
)

var (
	portsPerContainer = map[containerType]int{
		datagenType:  2,
		valkeyType:   2,
		directorType: 2,
	}
	imageNames = map[containerType]string{
		datagenType:  "datagenminion",
		valkeyType:   "valkey",
		directorType: "director",
	}
)

// DockerHost is the struct representation of the Docker Host
type DockerHost struct {
	*envpb.DockerHostInfo
	environments   syncmap.SyncMap[string, *environment]
	directors      syncmap.SyncMap[string, *director]
	dockerEnv      *docker.Environment
	registry       string
	hostName       string
	processContext context.Context
}

// GetPort returns dockerHost port
func (dh *DockerHost) GetPort() int {
	return consts.DockerHostPort
}

// RegisterServiceServer registers the grpc server for dockerHost
func (dh *DockerHost) RegisterServiceServer(grpcServer *grpc.Server) {
	envpb.RegisterDockerHostServer(grpcServer, dh)
}

func (dh *DockerHost) Init(ctx context.Context, input *envpb.InitDHReq) (*envpb.Empty, error) {
	dh.registry = strings.TrimRightFunc(input.GetRegistry(), func(r rune) bool {
		return unicode.IsSpace(r) || r == '/'
	})
	dh.registry += "/"
	dh.DockerHostInfo = input.GetSelf()
	return &envpb.Empty{}, nil
}

func (dh *DockerHost) StartDirector(ctx context.Context, input *envpb.DirectorReq) (*envpb.DirectorInfo, error) {
	success := false
	directorPortChan := make(chan []int32, 1)

	numPorts := portsPerContainer[directorType]
	portRequestChan <- portRequest{
		numPorts: numPorts,
		response: directorPortChan,
	}
	directorPorts := <-directorPortChan
	defer func() {
		if !success {
			portReleaseChan <- directorPorts
		}
	}()
	if len(directorPorts) != numPorts {
		logger.Error(fmt.Sprintf("Not enough ports are available on DockerHost for environment %s director", input.GetEnvID()))
		return nil, errors.New("not enough ports are available on DockerHost")
	}

	tag := input.GetTag()
	if tag == "" {
		tag = defaultTag
	}

	image := dh.registry + imageNames[directorType] + ":" + tag
	if err := dh.dockerEnv.PullImage(image); err != nil {
		logger.Error(fmt.Sprintf("Failed to pull image %s", image), fdlogger.Fields{"error": err})
		return nil, errors.Wrap(err, "failed to pull director image")
	}

	name := fmt.Sprintf("%s_%s", input.GetEnvID(), imageNames[directorType])
	container, err := dh.buildContainer(name, image, tag)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to build a %s container for environment %s", imageNames[directorType], input.GetEnvID()), err)
		returnError := errors.Wrapf(err, "failed to build container")
		return nil, returnError
	}

	dir := newDirectorMinion(container, directorPorts[:2])
	defer func() {
		if !success {
			if err = dir.cleanup(); err != nil {
				logger.Error("Failed to cleanup container after failure", err)
			}
		}
	}()
	if err := dir.start(); err != nil {
		logger.Error(fmt.Sprintf("Failed to start director for environment %s", input.GetEnvID()), fdlogger.Fields{"error": err})
		return nil, errors.Wrap(err, "failed to start director")
	}
	dh.directors.Set(input.GetEnvID(), dir)
	success = true
	return dir.toProto(dh.GetAddress()), nil
}

func (dh *DockerHost) StopDirector(ctx context.Context, input *envpb.DirectorReq) (*envpb.Empty, error) {
	logger.Debug(fmt.Sprintf("StopDirector called for environment %s", input.GetEnvID()))
	if dir, exists := dh.directors.Borrow(input.GetEnvID()); exists {
		_, err := dh.Disconnect(ctx, &envpb.DisconnectDHReq{EnvID: input.GetEnvID()})
		if err != nil {
			return nil, errors.Wrap(err, "failed to disconnect director")
		}
		err = dir.cleanup()
		dh.directors.Return(input.GetEnvID())
		dh.directors.Delete(input.GetEnvID())
		if err != nil {
			logger.Error(fmt.Sprintf("Failed to stop director for environment %s", input.GetEnvID()), err)
			return nil, errors.Wrap(err, "failed to cleanup director")
		}
	} else {
		logger.Warn(fmt.Sprintf("Director for environment %s is not registered", input.GetEnvID()))
		return nil, errors.Errorf("director for environment %s is not registered", input.GetEnvID())
	}
	return &envpb.Empty{}, nil
}

// Connect is the protobuf method for connecting a director to the dockerHost
func (dh *DockerHost) Connect(ctx context.Context, input *envpb.ConnectDHReq) (*envpb.ConnectDHResp, error) {
	if input.GetEnvID() == "" {
		logger.Warn("Invalid input: environment identifier is required", fdlogger.Fields{"EnvID": input.GetEnvID()})
		return nil, errors.New("invalid input: environment identifier is required")
	}
	if _, exists := dh.environments.Get(input.GetEnvID()); !exists {
		env, err := newEnvironment(input)
		if err != nil {
			logger.Error("Failed to create a new environment", fdlogger.Fields{"error": err})
			return nil, errors.Wrap(err, "failed to create a new environment")
		}
		dh.environments.Set(input.GetEnvID(), env)
	} else {
		// TODO: Should we really error out if the director is already registered? How about if we need to restart the director? We need a good way of being able to stop and start the director without losing the environment.
		logger.Warn(fmt.Sprintf("%s director is already registered", input.GetEnvID()))
		return nil, errors.Errorf("%s director is already registered", input.GetEnvID())
	}
	logger.Info(fmt.Sprintf("%s director is registered", input.GetEnvID()))
	return &envpb.ConnectDHResp{HeartbeatInterval: int64(heartbeatInterval)}, nil
}

// Disconnect is the protobuf method for disconnecting a director from the dockerHost
func (dh *DockerHost) Disconnect(ctx context.Context, input *envpb.DisconnectDHReq) (*envpb.Empty, error) {
	if env, exists := dh.environments.Borrow(input.GetEnvID()); exists {
		err := env.cleanupAll()
		dh.environments.Return(input.GetEnvID())
		dh.environments.Delete(input.GetEnvID())
		if err != nil {
			logger.Error(fmt.Sprintf("Failed to cleanup environment %s", input.GetEnvID()), fdlogger.Fields{"error": err})
			return nil, errors.Wrap(err, "failed to cleanup environment")
		}
	} else {
		logger.Warn(fmt.Sprintf("Environment %s is not registered", input.GetEnvID()))
		return &envpb.Empty{}, nil
	}
	logger.Info(fmt.Sprintf("Environment %s is unregistered", input.GetEnvID()))
	return &envpb.Empty{}, nil
}

// RequestValkey requests a valkey container from the dockerHost
func (dh *DockerHost) RequestValkey(ctx context.Context, input *envpb.ValkeyReq) (*envpb.ValkeyMinion, error) {
	return nil, errors.New("not implemented")
}

// RequestClients is the protobuf method for requesting clients from the dockerHost
func (dh *DockerHost) RequestResources(ctx context.Context, input *envpb.ResourceReq) (*envpb.Minions, error) {
	logText := ""
	minionTypes := []containerType{}
	typeCheck := func(numMinions int32, minionTypeName string, minionType containerType) {
		if numMinions > 0 {
			if logText != "" {
				logText += ", "
			}
			logText += fmt.Sprintf("%s: %d", minionTypeName, numMinions)
			for i := 0; i < int(numMinions); i++ {
				minionTypes = append(minionTypes, minionType)
			}
		}
	}
	typeCheck(input.GetNumDatagenMinions(), "Datagen Minions", datagenType)
	logger.Info(fmt.Sprintf("%s director requesting resources (%s) for test %s", input.GetEnvID(), logText, input.GetTestID()))

	typeCount := make(map[containerType]int)
	if env, exists := dh.environments.Get(input.GetEnvID()); !exists {
		logger.Warn(fmt.Sprintf("Environment %s is not registered", input.GetEnvID()))
		return nil, errors.Errorf("environment %s is not registered", input.GetEnvID())
	} else {
		if _, ok := env.minions.Get(input.GetTestID()); ok {
			if err := env.minions.Exec(input.GetTestID(), func(minions []container) error {
				for _, minion := range minions {
					switch minion.(type) {
					case *datagenMinion:
						typeCount[ds3Type]++
					}
				}
				return nil
			}); err != nil {
				logger.Error(fmt.Sprintf("Failed to get minions for environment %s", input.GetEnvID()), fdlogger.Fields{"error": err})
			}
		}
	}

	success := false
	// get ports for client containers
	clientPortChan := make(chan []int32, 1)
	clientPorts := make([][]int32, len(minionTypes))

	for i := 0; i < len(minionTypes); i++ {
		portRequestChan <- portRequest{
			numPorts: portsPerContainer[minionTypes[i]],
			response: clientPortChan,
		}
		clientPorts[i] = <-clientPortChan
		defer func(index int) {
			if !success {
				portReleaseChan <- clientPorts[index]
			}
		}(i)
		if len(clientPorts[i]) != portsPerContainer[minionTypes[i]] {
			logger.Error(fmt.Sprintf("Not enough ports are available on DockerHost for %d containers for test %s", len(minionTypes), input.GetTestID()))
			return nil, errors.Errorf("Not enough ports are available on DockerHost for %d containers", len(minionTypes))
		}
	}
	containers := make([]container, len(minionTypes))
	imageExists := make(map[string]bool)
	tag := input.GetMinionTag()
	if tag == "" {
		tag = defaultTag
	}

	for i := 0; i < len(minionTypes); i++ {
		image := dh.registry + imageNames[minionTypes[i]] + ":" + tag
		if _, exists := imageExists[image]; !exists {
			if err := dh.dockerEnv.PullImage(image); err != nil {
				logger.Error(fmt.Sprintf("Failed to pull image %s", image), fdlogger.Fields{"error": err})
				return nil, errors.Wrap(err, "failed to pull image")
			}
			imageExists[image] = true
		}
		name := fmt.Sprintf("%s_%s-%d", imageNames[minionTypes[i]], input.GetEnvID(), typeCount[minionTypes[i]])
		typeCount[minionTypes[i]]++
		container, err := dh.buildContainer(name, image, tag)
		if err != nil {
			logger.Error(fmt.Sprintf("Failed to build a %s container for environment %s", imageNames[minionTypes[i]], input.GetEnvID()), fdlogger.Fields{"error": err})
			returnError := errors.Wrapf(err, "failed to build a %s container", imageNames[minionTypes[i]])
			return nil, returnError
		}
		switch minionTypes[i] {
		case ds3Type:
			containers[i] = newDS3Minion(container, clientPorts[i])
			logger.Debug(fmt.Sprintf("DS3 Minion %s built for environment %s", name, input.GetEnvID()))
		case warpType:
			containers[i] = newWarpMinion(container, clientPorts[i])
		}
		defer func(index int) {
			if !success {
				if err = containers[index].cleanup(); err != nil {
					logger.Error("Failed to cleanup container after failure", fdlogger.Fields{"error": err})
				}
			}
		}(i)
	}

	env, ok := dh.environments.Borrow(input.GetEnvID())
	if !ok {
		return nil, errors.Errorf("environment %s is not registered", input.GetEnvID())
	}
	defer dh.environments.Return(input.GetEnvID())
	if err := env.addTestContainers(input.GetTestID(), containers, input.GetPublicKey()); err != nil {
		logger.Error(fmt.Sprintf("Failed to add test %s to environment %s", input.GetTestID(), input.GetEnvID()), fdlogger.Fields{"error": err})
		return nil, errors.Wrap(err, "failed to add test to environment")
	}
	success = true
	ret := env.toProto(input.GetTestID(), dh.GetAddress())
	logger.Info(fmt.Sprintf("Resources allocated to test %s, numDS3: %d", input.GetTestID(), len(ret.GetDs3Minions())))
	return ret, nil
}

// ReleaseClients is the protobuf method for releasing clients from the dockerHost
func (dh *DockerHost) ReleaseResources(ctx context.Context, input *envpb.ReleaseReq) (*envpb.Empty, error) {
	logger.Info(fmt.Sprintf("Director %s releasing resources for test %s", input.GetEnvID(), input.GetTestID()))
	err := dh.environments.Exec(input.GetEnvID(), func(env *environment) error {
		return env.removeTest(input.GetTestID())
	})
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to remove test %s from environment %s", input.GetTestID(), input.GetEnvID()), fdlogger.Fields{"error": err})
		return nil, errors.Wrap(err, "failed to remove test from director")
	}
	return &envpb.Empty{}, nil
}

// Heartbeat is a keepalive message for director resources
func (dh *DockerHost) Heartbeat(ctx context.Context, input *envpb.Ping) (*envpb.Pong, error) {
	logger.Info(fmt.Sprintf("Director %s is alive", input.GetID()))
	err := dh.environments.Exec(input.GetID(), func(env *environment) error {
		env.heartbeat()
		return nil
	})
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to heartbeat director %s", input.GetID()), fdlogger.Fields{"error": err})
	}
	return &envpb.Pong{}, nil
}

func (dh *DockerHost) shutdown() {
	dh.environments.Range(func(id string, env *environment) bool {
		go func() {
			if _, err := dh.Disconnect(context.Background(), &envpb.DisconnectDHReq{EnvID: id}); err != nil {
				logger.Error(fmt.Sprintf("Failed to disconnect director %s on shutdown", id), fdlogger.Fields{"error": err})
			}
		}()
		return true
	})
}
