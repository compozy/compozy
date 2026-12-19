package headless

import "time"

// LaunchConfig applies to the next process. Existing drivers keep their process.
type LaunchConfig struct {
	Installer           *Installer
	DisableSandbox      bool
	MaxBrowserProcesses int
	IdleBrowserTimeout  time.Duration
}

func (p *Pool) launchConfig() LaunchConfig {
	if p.cfg.LaunchConfig != nil {
		return p.cfg.LaunchConfig()
	}
	return LaunchConfig{
		Installer:           p.cfg.Installer,
		DisableSandbox:      p.cfg.DisableSandbox,
		MaxBrowserProcesses: p.cfg.MaxBrowserProcesses,
		IdleBrowserTimeout:  p.cfg.IdleBrowserTimeout,
	}
}
