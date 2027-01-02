package config

import "slices"

const DefaultComputerWeight = 50

type ComputersConfig struct {
	AutomaticLimit           int  `toml:"automatic_limit"`
	LocalRunAgents           bool `toml:"local_run_agents"`
	LoadBalancing            bool `toml:"load_balancing"`
	DistributeSubagents      bool `toml:"distribute_subagents"`
	LocalLoadBalancingWeight int  `toml:"local_load_balancing_weight"`
}

func (c ComputersConfig) SubagentDistributionEnabled() bool {
	return c.LoadBalancing && c.DistributeSubagents
}

func DefaultComputersConfig() ComputersConfig {
	return ComputersConfig{LocalRunAgents: true, LocalLoadBalancingWeight: DefaultComputerWeight}
}

func IsComputerWeight(weight int) bool {
	return slices.Contains([]int{0, 25, DefaultComputerWeight, 100}, weight)
}

func (c ComputersConfig) Validate() error {
	if c.AutomaticLimit < 0 || c.AutomaticLimit > 100 {
		return ValidationError{Path: "computers.automatic_limit", Message: "must be between 0 and 100"}
	}
	if !IsComputerWeight(c.LocalLoadBalancingWeight) {
		return ValidationError{
			Path: "computers.local_load_balancing_weight", Message: "choose a weight of 0, 25, 50, or 100",
		}
	}
	return nil
}

type computersOverlay struct {
	AutomaticLimit           *int  `toml:"automatic_limit"`
	LocalRunAgents           *bool `toml:"local_run_agents"`
	LoadBalancing            *bool `toml:"load_balancing"`
	DistributeSubagents      *bool `toml:"distribute_subagents"`
	LocalLoadBalancingWeight *int  `toml:"local_load_balancing_weight"`
}

func (o computersOverlay) apply(dst *ComputersConfig) {
	if o.AutomaticLimit != nil {
		dst.AutomaticLimit = *o.AutomaticLimit
	}
	if o.LocalRunAgents != nil {
		dst.LocalRunAgents = *o.LocalRunAgents
	}
	if o.DistributeSubagents != nil {
		dst.DistributeSubagents = *o.DistributeSubagents
	}
	if o.LoadBalancing != nil {
		dst.LoadBalancing = *o.LoadBalancing
	}
	if o.LocalLoadBalancingWeight != nil {
		dst.LocalLoadBalancingWeight = *o.LocalLoadBalancingWeight
	}
}
