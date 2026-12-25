package cli

import (
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
)

var errTestPushNotAccepted = errors.New("no push service accepted the test notification")

func newRemotePushCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: "push", Short: "Manage phone notifications from this computer"}
	cmd.AddCommand(newRemotePushTestCommand(deps))
	return cmd
}

func newRemotePushTestCommand(deps commandDeps) *cobra.Command {
	var device string
	cmd := remoteVerb(deps, "test", "Send a test notification to your phones", cobra.NoArgs,
		func(cmd *cobra.Command, client remoteCommandClient, _ []string) error {
			if cmd.Flags().Changed("device") && strings.TrimSpace(device) == "" {
				return newCLIUsageError("--device requires a device ID")
			}
			result, err := client.SendRemoteTestPush(cmd.Context(), contract.RemotePushTestRequest{
				DeviceID: remoteproto.DeviceID(strings.TrimSpace(device)),
			})
			if err != nil {
				return err
			}
			if err := writeCommandOutput(cmd, outputBundle{jsonValue: result, human: func() (string, error) {
				return testPushSummary(result)
			}}); err != nil {
				return err
			}
			if remoteproto.PushTestResult(result).Accepted() == 0 {
				return errTestPushNotAccepted
			}
			return nil
		})
	cmd.Flags().StringVar(&device, "device", "", "Send only to the phone with this device ID")
	return cmd
}

func testPushSummary(result contract.RemotePushTestResponse) (string, error) {
	var output strings.Builder
	table := tabwriter.NewWriter(&output, 0, 4, 2, ' ', 0)
	for _, phone := range result.Results {
		label := string(phone.DeviceID)
		if phone.Name != "" && phone.Name != label {
			label = fmt.Sprintf("%s (%s)", phone.Name, phone.DeviceID)
		}
		_, _ = fmt.Fprintf(table, "%s\t%s\n", label,
			pushStageText(phone.Stage, phone.Platform, phone.Reason, phone.ProviderCode))
	}
	if err := table.Flush(); err != nil {
		return "", err
	}
	_, _ = fmt.Fprintf(&output, humanLabel("%s of %s phones: the push service accepted the test notification."),
		humanNumber(int64(remoteproto.PushTestResult(result).Accepted())), humanNumber(int64(len(result.Results))))
	return output.String(), nil
}

// pushStageText describes how far one notification went. The provider code of an accepted message is an ID, so
// only a rejection shows it.
func pushStageText(stage, platform, reason, code string) string {
	service := map[string]string{
		remoteproto.PushPlatformAPNs: "Apple", remoteproto.PushPlatformFCM: "Google",
	}[platform]
	if service == "" {
		service = "the push service"
	}
	switch stage {
	case remoteproto.PushStateProviderAccepted:
		return humanLabel("delivered to " + service)
	case remoteproto.PushStateProviderRejected:
		text := humanLabel("rejected by " + service)
		switch code {
		case "":
			return text
		case "Unregistered", "UNREGISTERED", "BadDeviceToken", "ExpiredToken":
			return text + ": " + humanLabel("token no longer valid")
		default:
			return text + ": " + code
		}
	case remoteproto.PushStateDropped:
		if text, known := pushDropReasons[reason]; known {
			reason = humanLabel(text)
		}
		if reason == "" {
			return humanLabel("not sent")
		}
		return humanLabel("dropped: ") + reason
	default:
		return humanLabel("queued: no push service result yet")
	}
}

var pushDropReasons = map[string]string{
	remoteproto.PushReasonNotEligible:    "this computer does not admit the phone now",
	remoteproto.PushReasonDeviceRevoked:  "the phone was removed from your account",
	remoteproto.PushReasonNotRegistered:  "notifications are not allowed on the phone",
	remoteproto.PushReasonKindDisabled:   "this notification type is off on the phone",
	remoteproto.PushReasonComputerMuted:  "notifications muted for this computer",
	remoteproto.PushReasonNotSameAccount: "the phone belongs to another account",
	remoteproto.PushReasonPlanRequired:   "phone notifications are part of Pro",
	remoteproto.PushReasonSuperseded:     "a newer notification replaced it",
	remoteproto.PushReasonResolved:       "the request was already answered",
	remoteproto.PushReasonExpired:        "it expired before the push service accepted it",
}

// remotePushLines reports phone notifications under the remote access status.
func remotePushLines(push *remoteproto.PushStatus) string {
	if push == nil {
		return ""
	}
	if !push.Enabled {
		return humanLabel("\nPush       off")
	}
	phones := fmt.Sprintf(humanLabel("%s phones"), humanNumber(int64(push.Recipients)))
	if push.Recipients == 1 {
		phones = humanLabel("1 phone")
	}
	lines := fmt.Sprintf(humanLabel("\nPush       on · preview %s · %s"), push.Preview, phones)
	if push.LastEventAt != nil {
		at := pushTimestamp(*push.LastEventAt)
		if push.LastStage != "" {
			at += " (" + pushStageText(push.LastStage, push.LastPlatform, "", "") + ")"
		}
		lines += fmt.Sprintf(humanLabel("\nLast notification  %s"), at)
	}
	if push.LastError != nil {
		lines += fmt.Sprintf(
			humanLabel("\nPush error  %s (%s)"),
			humanLabel(push.LastError.Message),
			push.LastError.Code,
		)
	}
	return lines
}

func pushTimestamp(value time.Time) string {
	if usePortuguese() {
		return value.Local().Format("02/01/2006 15:04:05")
	}
	return value.Local().Format(time.DateTime)
}
