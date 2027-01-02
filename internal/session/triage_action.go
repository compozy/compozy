package session

import "github.com/compozy/compozy/internal/heartbeat"

func linkedGuidance(actions []heartbeat.ActionDecl, id string) []heartbeat.ActionDecl {
	for _, a := range actions {
		if a.ID == id {
			return []heartbeat.ActionDecl{a}
		}
	}
	return []heartbeat.ActionDecl{}
}
