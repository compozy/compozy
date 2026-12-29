//go:build !darwin && !linux && !windows

package hostmodel

import "context"

func detect(context.Context) Model { return Model{} }
