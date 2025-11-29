package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/watsonmf/Resume/cmd/minionutils"
	"github.com/watsonmf/Resume/pkg/docker"
	"github.com/watsonmf/Resume/pkg/fdlogger"
	"github.com/watsonmf/Resume/pkg/syncmap"
)

var (
	logger             *fdlogger.Logger
	dockerHostLockFile = os.TempDir() + "/dockerHost.lock"
)

func main() {
	var err error
	logger = fdlogger.New(context.Background())
	logger.SetLevel(fdlogger.DEBUG)
	defer logger.Close()
	host, err := os.Hostname()
	if err != nil {
		logger.Error("Failed to get hostname", fdlogger.Fields{"Error": err})
		return
	}
	logger.Debug("Initializing Docker Environment")
	dockerEnv, err := docker.NewLocalEnvironment()
	if err != nil {
		logger.Error("Failed to create local docker environment", fdlogger.Fields{"Error": err})
		return
	}
	startPortManager()
	dockerHost := &DockerHost{
		dockerEnv:      dockerEnv,
		hostName:       host,
		processContext: context.Background(),
		directors:      syncmap.New[string, *director](),
		environments:   syncmap.New[string, *environment](),
	}

	systemInterruptChannel := make(chan os.Signal, 1)
	signal.Notify(systemInterruptChannel, os.Interrupt, syscall.SIGTERM, syscall.SIGINT)
	lockFile, err := os.Create(dockerHostLockFile)
	if err != nil {
		logger.Error("Failed to create lock file", fdlogger.Fields{"Error": err})
		return
	}
	defer func() {
		if err := lockFile.Close(); err != nil {
			logger.Error("Failed to close lock file", fdlogger.Fields{"Error": err})
		}
		if err := os.Remove(dockerHostLockFile); err != nil {
			logger.Error("Failed to remove lock file", fdlogger.Fields{"Error": err})
		}
	}()
	go func() {
		for {
			<-systemInterruptChannel
			if _, err := os.Stat(dockerHostLockFile); errors.Is(err, os.ErrNotExist) {
				logger.Info("Received interrupt signal, shutting down")
				dockerHost.shutdown()
				os.Exit(0)
			} else {
				logger.Warn(fmt.Sprintf("Received interrupt signal, but lock file %s exists. Ignoring interrupt", dockerHostLockFile))
			}
		}
	}()
	go dockerHost.heartbeatLoop()

	logger.Info("Begin Listening")
	err = minionutils.InitializeServerAndListener(dockerHost)
	if err != nil {
		logger.Error(fmt.Sprintf("Failed to initialize server and listener: %v", err), fdlogger.Fields{"Error": err})
		return
	}
}
