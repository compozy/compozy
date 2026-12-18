package automation

import modelpkg "github.com/compozy/compozy/internal/automation/model"

type InstanceTarget = modelpkg.InstanceTarget
type InstanceEvent = modelpkg.InstanceEvent
type InstanceEventDelivery = modelpkg.InstanceEventDelivery
type InstanceEventSink = modelpkg.InstanceEventSink

var ErrInstanceEventQueueFull = modelpkg.ErrInstanceEventQueueFull

var ErrTriggerTargetInstanceNotFound = modelpkg.ErrTriggerTargetInstanceNotFound
