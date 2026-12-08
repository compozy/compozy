package acp

import (
	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/store"
)

func (p *AgentProcess) storeAdvertisedCommands(id acpsdk.SessionId, commands []store.SessionAdvertisedCommand) {
	p.sessionRoutes.mu.Lock()
	defer p.sessionRoutes.mu.Unlock()
	if p.sessionRoutes.routeLocked(id) != sessionUpdateRouteBound ||
		(p.sessionRoutes.commandsExpected != "" && id != p.sessionRoutes.commandsExpected) {
		return
	}
	if p.sessionRoutes.commands == nil {
		p.sessionRoutes.commands = make(map[acpsdk.SessionId][]store.SessionAdvertisedCommand)
	}
	if _, exists := p.sessionRoutes.commands[id]; !exists && len(p.sessionRoutes.commands) >= 4 {
		p.sessionRoutes.commandsRefused++
		return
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

// expectAdvertisedCommands limits load and resume snapshots to the requested session.
func (p *AgentProcess) expectAdvertisedCommands(id acpsdk.SessionId) {
	p.sessionRoutes.mu.Lock()
	defer p.sessionRoutes.mu.Unlock()
	p.sessionRoutes.commandsExpected = id
	for key := range p.sessionRoutes.commands {
		if key != id {
			delete(p.sessionRoutes.commands, key)
		}
	}
}

// SetSessionStateHandler installs the idle notification handler after the process becomes current.
func (p *AgentProcess) SetSessionStateHandler(handler func(*AgentProcess)) {
	if handler == nil {
		p.sessionStateHandler.Store(nil)
		return
	}
	p.sessionStateHandler.Store(&handler)
}
