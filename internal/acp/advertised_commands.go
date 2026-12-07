package acp

import (
	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/store"
)

func (p *AgentProcess) storeAdvertisedCommands(id acpsdk.SessionId, commands []store.SessionAdvertisedCommand) {
	p.sessionRoutes.mu.Lock()
	defer p.sessionRoutes.mu.Unlock()
	if p.sessionRoutes.routeLocked(id) != sessionUpdateRouteBound {
		return
	}
	if p.sessionRoutes.commands == nil {
		p.sessionRoutes.commands = make(map[acpsdk.SessionId][]store.SessionAdvertisedCommand)
	}
	if _, exists := p.sessionRoutes.commands[id]; !exists && len(p.sessionRoutes.commands) >= 4 {
		for key := range p.sessionRoutes.commands {
			delete(p.sessionRoutes.commands, key)
			break
		}
	}
	p.sessionRoutes.commands[id] = store.CloneSessionAdvertisedCommands(commands)
}

// LatestAdvertisedCommands returns only the confirmed route's latest replacement set.
func (p *AgentProcess) LatestAdvertisedCommands() ([]store.SessionAdvertisedCommand, bool) {
	p.sessionRoutes.mu.Lock()
	defer p.sessionRoutes.mu.Unlock()
	if p.sessionRoutes.bound == "" {
		return nil, false
	}
	commands, exists := p.sessionRoutes.commands[p.sessionRoutes.bound]
	return store.CloneSessionAdvertisedCommands(commands), exists
}
