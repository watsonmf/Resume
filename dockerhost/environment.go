package main

import (
	"fmt"
	"time"

	"github.com/pkg/errors"
	"go.uber.org/multierr"

	envpb "github.com/watsonmf/Resume/api/proto/env"
	"github.com/watsonmf/Resume/pkg/syncmap"
)

type environment struct {
	minions       syncmap.SyncMap[string, []container]
	lastHeartbeat time.Time
}

func newEnvironment(input *envpb.ConnectDHReq) (*environment, error) {
	return &environment{
		minions:       syncmap.New[string, []container](),
		lastHeartbeat: time.Now(),
	}, nil
}

func (e *environment) heartbeat() {
	e.lastHeartbeat = time.Now()
}

func (e *environment) getLastHeartbeat() time.Time {
	return e.lastHeartbeat
}

func (e *environment) addTestContainers(testID string, minions []container, publicKey string) error {
	for _, m := range minions {
		logger.Debug(fmt.Sprintf("adding minion %s for test %s", m.getName(), testID))
		if err := m.initialize(); err != nil {
			return errors.Wrapf(err, "failed to initialize minion %s for test %s", m.getName(), testID)
		}

		if err := m.setAuthorizedKeys(publicKey); err != nil {
			return errors.Wrapf(err, "failed to set authorized keys for minion %s for test %s", m.getName(), testID)
		}

		if err := m.start(); err != nil {
			return errors.Wrapf(err, "failed to start minion %s for test %s", m.getName(), testID)
		}
	}

	existingMinions, ok := e.minions.Borrow(testID)
	if ok {
		logger.Debug(fmt.Sprintf("Adding %d minions to existing %d minions for test %s", len(minions), len(existingMinions), testID))
		minions = append(existingMinions, minions...)
		e.minions.Return(testID)
	} else {
		logger.Debug(fmt.Sprintf("Setting %d minions for test %s", len(minions), testID))
		e.minions.Set(testID, minions)
	}

	return nil
}

func (e *environment) removeTest(testID string) error {
	if _, ok := e.minions.Get(testID); !ok {
		return errors.Errorf("test %s does not exist", testID)
	}
	err := e.minions.Exec(testID, func(minionList []container) error {
		var retErr error
		for _, minion := range minionList {
			if err := minion.cleanup(); err != nil {
				retErr = multierr.Append(retErr, err)
			}
		}
		return retErr
	})
	e.minions.Delete(testID)
	return err
}

func (e *environment) cleanupAll() error {
	var retErr error
	e.minions.Range(func(testID string, minionList []container) bool {
		for _, minion := range minionList {
			if err := minion.cleanup(); err != nil {
				retErr = multierr.Append(retErr, errors.Wrap(err, fmt.Sprintf("failed to cleanup minion %s for test %s", minion.getName(), testID)))
			}
		}
		return true
	})

	return errors.Wrap(retErr, "failed to cleanup all minions")
}

func (e *environment) toProto(testID, address string) *envpb.Minions {
	ret := &envpb.Minions{}
	err := e.minions.Exec(testID, func(minionList []container) error {
		for _, minion := range minionList {
			switch m := minion.(type) {
			case *ds3Minion:
				if ret.Ds3Minions == nil {
					ret.Ds3Minions = make([]*envpb.DS3Minion, 0)
				}
				ret.Ds3Minions = append(ret.Ds3Minions, m.toProto(address))
			case *warp:
				if ret.Warps == nil {
					ret.Warps = make([]*envpb.Warp, 0)
				}
				ret.Warps = append(ret.Warps, m.toProto(address))
			default:
				logger.Error(fmt.Sprintf("unknown minion type %T in test: %s", m, testID))
			}
		}
		return nil
	})
	if err != nil {
		logger.Error(fmt.Sprintf("THIS CAN'T HAPPEN - failed to generate ProtoBuf message for clients for test %s", testID))
	}
	return ret
}
