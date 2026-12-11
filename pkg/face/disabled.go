//go:build !faceopencv

package face

import (
	"context"
	"errors"
)

const Available = false

func newEngine(string) (Engine, error) { return nil, errors.New(UnavailableMessage) }

func InstallModels(context.Context, string) error { return errors.New(UnavailableMessage) }
