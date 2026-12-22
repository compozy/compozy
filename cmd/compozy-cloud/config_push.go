// SPDX-License-Identifier: FSL-1.1-MIT

package main

import (
	"errors"

	"github.com/compozy/compozy/internal/cloud"
	"github.com/compozy/compozy/internal/cloud/push"
)

const (
	envAPNsKey     = "COMPOZY_CLOUD_APNS_KEY" // #nosec G101 -- environment variable name.
	envAPNsKeyID   = "COMPOZY_CLOUD_APNS_KEY_ID"
	envAPNsTeamID  = "COMPOZY_CLOUD_APNS_TEAM_ID"
	envAPNsTopic   = "COMPOZY_CLOUD_APNS_TOPIC"
	envAPNsOrigin  = "COMPOZY_CLOUD_APNS_API_ORIGIN"
	envFCMKey      = "COMPOZY_CLOUD_FCM_CREDENTIALS" // #nosec G101 -- environment variable name.
	envFCMOrigin   = "COMPOZY_CLOUD_FCM_API_ORIGIN"
	envFCMTokenURL = "COMPOZY_CLOUD_FCM_TOKEN_URL" // #nosec G101 -- environment variable name.
	errPushPartial = "APNs requires COMPOZY_CLOUD_APNS_KEY, COMPOZY_CLOUD_APNS_KEY_ID, " +
		"COMPOZY_CLOUD_APNS_TEAM_ID, and COMPOZY_CLOUD_APNS_TOPIC"
)

// loadPush reads the optional APNs and FCM credentials. A platform without credentials stays off.
func loadPush(getenv func(string) string, environment string) (cloud.PushConfig, error) {
	var config cloud.PushConfig
	apns := push.APNsConfig{
		KeyPEM: []byte(getenv(envAPNsKey)), KeyID: getenv(envAPNsKeyID),
		TeamID: getenv(envAPNsTeamID), Topic: getenv(envAPNsTopic),
	}
	if environment == development {
		apns.Production, apns.Sandbox = getenv(envAPNsOrigin), getenv(envAPNsOrigin)
	}
	switch {
	case len(apns.KeyPEM) > 0 && apns.KeyID != "" && apns.TeamID != "" && apns.Topic != "":
		sender, err := push.NewAPNs(apns)
		if err != nil {
			return cloud.PushConfig{}, err
		}
		config.APNs = sender
	case len(apns.KeyPEM) > 0 || apns.KeyID != "" || apns.TeamID != "" || apns.Topic != "":
		return cloud.PushConfig{}, errors.New(errPushPartial)
	}
	if credentials := getenv(envFCMKey); credentials != "" {
		fcm := push.FCMConfig{Credentials: []byte(credentials)}
		if environment == development {
			fcm.Endpoint, fcm.TokenURL = getenv(envFCMOrigin), getenv(envFCMTokenURL)
		}
		sender, err := push.NewFCM(fcm)
		if err != nil {
			return cloud.PushConfig{}, err
		}
		config.FCM = sender
	}
	return config, nil
}
