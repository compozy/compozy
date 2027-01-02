// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration && (darwin || linux)

package api_test

import (
	"bytes"
	"encoding/json/v2"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/remotetest"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	phoneFixtureAgent = "phone-agent"

	phoneReplyPrompt      = "Reply to the phone"
	phoneReplyText        = "The phone reply is ready."
	phoneHoldPrompt       = "Hold the phone turn"
	phoneHoldText         = "The phone turn is open."
	phonePermissionPrompt = "Edit the protected file"

	fieldNotAllowedCode     = "field_not_allowed_for_device_kind"
	operationNotAllowedCode = "operation_not_allowed_for_device_kind"
	attachmentRefusedCode   = "attachment_type_not_allowed_for_device_kind"
)

func TestDaemonPhone(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	t.Run("Should limit a phone to its operations through the hosted route", func(t *testing.T) {
		t.Parallel()
		reserveDaemonLab(t)
		f, _ := newHostedAuthFixture(t)
		home := filepath.Join(root, "host")
		registerPhoneAgent(t, home)
		host, ring, id := startHostedDaemon(t, f, home, "")
		host.uds(t, http.MethodPatch, contract.RemotePath, contract.RemotePatchRequest{CloudRoute: new(true)}).
			expect(t, http.StatusOK, string(id))
		waitHostedRouteReady(t, host)
		connector := waitHostedConnector(t, home, 0)
		workspace := registerOperatorWorkspace(t, host, t.TempDir())
		phone := connectHostedPhone(t, f, host, home, id)

		assertPhoneSteering(t, phone, workspace)
		assertPhoneRefusals(t, phone, workspace)
		assertPhoneImages(t, phone, host, home, workspace)
		assertPhonePermissionAnswers(t, phone, host, workspace)
		assertPhoneClarificationAnswers(t, phone, host, workspace)
		assertPhoneManagement(t, phone, host, home)

		// IT-022, Invariant 3. A restart keeps the remote session, the device kind, and the refusals.
		host.stop()
		host, _ = startConfiguredDaemonAccount(t, f, home, daemonAccountBoot{
			keyring: ring, options: hostedRouteOptions(t, home),
		})
		waitForHostLease(t, host)
		waitHostedConnector(t, home, connector.PID)
		waitHostedRouteReady(t, host)
		phone.tunnel = dialHostedTunnel(t, f, home)
		phone.request(t, http.MethodGet, "/api/workspaces/"+workspace+"/sessions", nil).
			expect(t, http.StatusOK, "sessions")
		phone.request(t, http.MethodPost, computerInvokePath(toolspkg.ToolIDSessionList), map[string]any{}).
			expect(t, http.StatusForbidden, operationNotAllowedCode)
	})
}

// registerPhoneAgent scripts the turns that a phone starts, holds, and answers.
func registerPhoneAgent(t *testing.T, home string) {
	t.Helper()
	turn := func(name, prompt string, steps ...acpmock.Step) acpmock.TurnFixture {
		return acpmock.TurnFixture{Name: name, Match: acpmock.TurnMatch{UserTextContains: prompt}, Steps: steps}
	}
	fixture := acpmock.Fixture{Version: acpmock.FixtureVersion, Agents: []acpmock.AgentFixture{{
		Name: phoneFixtureAgent, Provider: acpmock.ProviderName, Permissions: "approve-reads", PromptImages: true,
		Turns: []acpmock.TurnFixture{
			turn("reply", phoneReplyPrompt, acpmock.Step{Kind: acpmock.StepKindAssistant, Text: phoneReplyText}),
			turn("hold", phoneHoldPrompt,
				acpmock.Step{Kind: acpmock.StepKindAssistant, Text: phoneHoldText},
				acpmock.Step{
					Kind:          acpmock.StepKindDriverControl,
					DriverControl: &acpmock.DriverControlStep{Action: acpmock.DriverControlBlockUntilCancel},
				},
			),
			turn("permission", phonePermissionPrompt, acpmock.Step{
				Kind: acpmock.StepKindPermission, ToolCallID: "phone-permission", Title: "Modify protected file",
				ToolKind: "edit", Path: "protected.txt", Status: "pending",
				ExpectDecision: "allow-once", EmitDecision: true,
			}),
		},
	}}}
	data, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "phone.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	registerComputerACP(t, home, acpmock.RegisterOptions{
		FixturePath: path, AgentName: phoneFixtureAgent, ProviderName: acpmock.ProviderName,
	})
}

// hostedPhone is one phone with a remote session minted through the hosted route.
type hostedPhone struct {
	f       authFixture
	tunnel  *remotetest.Tunnel
	device  remoteTestDevice
	session remoteproto.MintResponse
}

func connectHostedPhone(
	t *testing.T, f authFixture, host daemonAccountFixture, home string, computer remoteproto.ComputerID,
) *hostedPhone {
	t.Helper()
	device, epoch := enrollRemotePhone(t, f, hostedFixtureEmail, "hosted-phone")
	testutil.Eventually(t, "host applies the phone enrollment", 5*time.Second, func() bool {
		return readRemoteHostSnapshot(t, host).SecurityEpoch >= epoch
	})
	reply := remoteCloudRequest(t, f, device, http.MethodPost, "/v1/computers/"+string(computer)+"/grants",
		map[string]string{"route": string(remoteproto.RouteCloud)})
	reply.expect(t, http.StatusOK, "grant")
	grant := authJSON[remoteproto.GrantResponse](t, reply).Grant
	tunnel := dialHostedTunnel(t, f, home)
	return &hostedPhone{
		f: f, tunnel: tunnel, device: device, session: mintRemote(t, tunnel, device, grant, f.clock.Now()),
	}
}

// dialHostedTunnel opens the inner tunnel through the connector, as a phone does over the public hostname.
func dialHostedTunnel(t *testing.T, f authFixture, home string) *remotetest.Tunnel {
	t.Helper()
	edge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		connector, err := readHostedConnector(home)
		if err != nil {
			http.NotFound(w, req)
			return
		}
		req.Host = connector.Hostname
		httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: connector.Address}).ServeHTTP(w, req)
	}))
	t.Cleanup(edge.Close)
	address := edge.Listener.Addr().String()
	return remotetest.DialTunnel(t, address, remotetest.TunnelDescriptor(t, address), f.clock.Now)
}

func (p *hostedPhone) input(t *testing.T, method, path string, input any) *http.Request {
	t.Helper()
	return remotetest.TunnelAuthorizedRequest(
		t, method, path, input, p.device.key, p.session.Credential, p.f.clock.Now(),
	)
}

func (p *hostedPhone) send(t *testing.T, request *http.Request) authReply {
	t.Helper()
	status, body := p.tunnel.Request(t, request)
	return authReply{Response: &http.Response{StatusCode: status}, body: body}
}

func (p *hostedPhone) request(t *testing.T, method, path string, input any) authReply {
	t.Helper()
	return p.send(t, p.input(t, method, path, input))
}

// prompt asks for the admission result only, so the reply does not wait for the turn.
func (p *hostedPhone) prompt(t *testing.T, sessionPath string, input map[string]any) authReply {
	t.Helper()
	request := p.input(t, http.MethodPost, sessionPath+"/prompt", input)
	request.Header.Set("Accept", "application/json")
	return p.send(t, request)
}

func (p *hostedPhone) startTurn(t *testing.T, sessionPath, message, key string, attachments ...any) {
	t.Helper()
	input := map[string]any{"message": message, "message_id": "m_" + key, "idempotency_key": "k_" + key}
	if len(attachments) > 0 {
		input["attachments"] = attachments
	}
	reply := p.prompt(t, sessionPath, input)
	// A turn that waits in the queue is also a new prompt.
	status := http.StatusOK
	if reply.StatusCode == http.StatusAccepted {
		status = http.StatusAccepted
	}
	reply.expect(t, status, "m_"+key)
	if authJSON[contract.SendPromptResultResponse](t, reply).Prompt.Replayed {
		t.Fatalf("a new prompt %q was reported as a replay", key)
	}
}

func (p *hostedPhone) createSession(t *testing.T, workspace, name string) string {
	t.Helper()
	reply := p.request(t, http.MethodPost, controllerSessions, map[string]any{
		"workspace": workspace, "agent_name": phoneFixtureAgent, "name": name, "idempotency_key": name,
	})
	reply.expect(t, http.StatusCreated, name)
	created := authJSON[contract.SessionResponse](t, reply).Session
	if created.WorkspaceID != workspace || created.AgentName != phoneFixtureAgent {
		t.Fatalf("phone session = %s/%s, want %s/%s",
			created.WorkspaceID, created.AgentName, workspace, phoneFixtureAgent)
	}
	path := "/api/workspaces/" + workspace + "/sessions/" + created.ID
	testutil.Eventually(t, "phone session is available", 6*time.Second, func() bool {
		status := p.request(t, http.MethodGet, path+"/status", nil)
		return status.StatusCode == http.StatusOK && !bytes.Contains(status.body, []byte(`"state":"pending"`))
	})
	return path
}

func (p *hostedPhone) transcript(t *testing.T, sessionPath string) contract.SessionTranscriptResponse {
	t.Helper()
	reply := p.request(t, http.MethodGet, sessionPath+"/transcript", nil)
	reply.expect(t, http.StatusOK, "entries")
	return authJSON[contract.SessionTranscriptResponse](t, reply)
}

func (p *hostedPhone) awaitTranscript(t *testing.T, sessionPath, text string) contract.SessionTranscriptResponse {
	t.Helper()
	var result contract.SessionTranscriptResponse
	testutil.Eventually(t, "phone transcript shows "+text, 8*time.Second, func() bool {
		result = p.transcript(t, sessionPath)
		return slices.ContainsFunc(result.Entries, func(entry transcript.Entry) bool {
			return entry.Message.Role != "user" && messageContains(entry.Message, text)
		})
	})
	return result
}

func messageContains(message transcript.UIMessage, text string) bool {
	return slices.ContainsFunc(message.Parts, func(part transcript.UIMessagePart) bool {
		return strings.Contains(part.Text, text)
	})
}

func (p *hostedPhone) awaitInteraction(t *testing.T, sessionPath, kind string) contract.PendingInteractionPayload {
	t.Helper()
	var pending contract.PendingInteractionPayload
	testutil.Eventually(t, "phone sees the pending "+kind, 8*time.Second, func() bool {
		reply := p.request(t, http.MethodGet, sessionPath+"/pending-interactions", nil)
		reply.expect(t, http.StatusOK, "interactions")
		interactions := authJSON[contract.SessionInteractionsResponse](t, reply).Interactions
		index := slices.IndexFunc(interactions, func(interaction contract.PendingInteractionPayload) bool {
			return interaction.Kind == kind && interaction.Status == store.PendingInteractionStatusPending
		})
		if index < 0 {
			return false
		}
		pending = interactions[index]
		return true
	})
	return pending
}

func (p *hostedPhone) awaitOutcome(
	t *testing.T, sessionPath, requestID string,
) contract.SessionInteractionOutcomeResponse {
	t.Helper()
	var outcome contract.SessionInteractionOutcomeResponse
	testutil.Eventually(t, "interaction outcome is stored", 5*time.Second, func() bool {
		reply := p.request(t, http.MethodGet, sessionPath+"/interactions/"+requestID, nil)
		reply.expect(t, http.StatusOK, requestID)
		outcome = authJSON[contract.SessionInteractionOutcomeResponse](t, reply)
		return outcome.Status == store.PendingInteractionStatusResolved
	})
	return outcome
}

// assertPhoneSteering covers the admitted journey of IT-022.
func assertPhoneSteering(t *testing.T, phone *hostedPhone, workspace string) {
	t.Helper()
	options := phone.request(t, http.MethodGet, "/api/mobile/session-options", nil)
	options.expect(t, http.StatusOK, workspace)
	choices := authJSON[contract.MobileSessionOptionsResponse](t, options)
	if !slices.ContainsFunc(choices.Agents, func(agent contract.MobileAgentOption) bool {
		return agent.Name == phoneFixtureAgent
	}) {
		t.Fatalf("phone agent choices = %+v, want %s", choices.Agents, phoneFixtureAgent)
	}

	path := phone.createSession(t, workspace, "Phone steering")
	id := filepath.Base(path)
	phone.request(t, http.MethodGet, "/api/workspaces/"+workspace+"/sessions", nil).expect(t, http.StatusOK, id)
	phone.request(t, http.MethodGet, controllerSessions+"?all_workspaces=true", nil).expect(t, http.StatusOK, id)
	phone.request(t, http.MethodGet, path+"/pending-interactions", nil).expect(t, http.StatusOK, "interactions")

	phone.startTurn(t, path, phoneReplyPrompt, "phone_reply")
	replay := phone.prompt(t, path, map[string]any{
		"message": phoneReplyPrompt, "message_id": "m_phone_reply", "idempotency_key": "k_phone_reply",
	})
	replay.expect(t, http.StatusAccepted, "m_phone_reply")
	if !authJSON[contract.SendPromptResultResponse](t, replay).Prompt.Replayed {
		t.Fatal("the repeated phone prompt was not reported as a replay")
	}
	stored := 0
	for _, entry := range phone.awaitTranscript(t, path, phoneReplyText).Entries {
		if entry.Message.Role == "user" && messageContains(entry.Message, phoneReplyPrompt) {
			stored++
		}
	}
	if stored != 1 {
		t.Fatalf("one idempotency key stored %d prompts, want 1", stored)
	}

	held := phone.createSession(t, workspace, "Phone stop")
	phone.startTurn(t, held, phoneHoldPrompt, "phone_hold")
	phone.awaitTranscript(t, held, phoneHoldText)
	phone.request(t, http.MethodPost, held+"/stop", map[string]any{"wait": false}).
		expect(t, http.StatusAccepted, "stopping")
	testutil.Eventually(t, "phone stops its session", 10*time.Second, func() bool {
		reply := phone.request(t, http.MethodGet, held, nil)
		reply.expect(t, http.StatusOK, "session")
		return authJSON[contract.SessionResponse](t, reply).Session.State == session.StateStopped
	})
}

// assertPhoneRefusals covers the refused fields and routes of IT-022. Business Rule 18, Invariant 3.
func assertPhoneRefusals(t *testing.T, phone *hostedPhone, workspace string) {
	t.Helper()
	path := phone.createSession(t, workspace, "Phone refusals")
	// Computer distribution IT-022 keeps ordinary phone creates and rejects host placement.
	phone.request(t, http.MethodPost, contract.HostCapacityPath, contract.HostCapacityRequest{RepositoryKey: "project"}).
		expect(t, http.StatusForbidden, operationNotAllowedCode)
	phone.request(t, http.MethodPost, contract.HostReservationsPath, contract.HostReservationRequest{RequestID: "phone"}).
		expect(t, http.StatusForbidden, operationNotAllowedCode)
	for _, tc := range []struct {
		path, field string
		value       any
		input       map[string]any
	}{
		{controllerSessions, "scope", "workspace", map[string]any{"workspace": workspace}},
		{controllerSessions, "workspace_path", t.TempDir(), map[string]any{"agent_name": phoneFixtureAgent}},
		{
			path + "/prompt", "runtime", map[string]string{"provider": acpmock.ProviderName},
			map[string]any{"message": phoneReplyPrompt, "message_id": "m_runtime", "idempotency_key": "k_runtime"},
		},
	} {
		tc.input[tc.field] = tc.value
		reply := phone.request(t, http.MethodPost, tc.path, tc.input)
		reply.expect(t, http.StatusForbidden, fieldNotAllowedCode)
		if refused := authJSON[contract.ErrorPayload](t, reply); refused.Field != tc.field {
			t.Fatalf("refused field = %q, want %q", refused.Field, tc.field)
		}
	}
	phone.request(t, http.MethodPost, computerInvokePath(toolspkg.ToolIDSessionList), map[string]any{}).
		expect(t, http.StatusForbidden, operationNotAllowedCode)
	if entries := phone.transcript(t, path).Entries; slices.ContainsFunc(entries, func(entry transcript.Entry) bool {
		return entry.Message.Role == "user"
	}) {
		t.Fatalf("a refused phone prompt reached the transcript: %+v", entries)
	}
}

// assertPhoneImages covers IT-035. Business Rule 18b, Invariant 20.
func assertPhoneImages(t *testing.T, phone *hostedPhone, host daemonAccountFixture, home, workspace string) {
	t.Helper()
	path := phone.createSession(t, workspace, "Phone images")
	other := phone.createSession(t, workspace, "Other images")
	picture := phonePNG(t, 2)
	upload := func(target, name string, data []byte) authReply {
		body, contentType := attachmentForm(t, name, data)
		request := phone.input(t, http.MethodPost, target+"/attachments", nil)
		request.Body, request.GetBody = io.NopCloser(body), nil
		request.ContentLength = int64(body.Len())
		request.Header.Set("Content-Type", contentType)
		return phone.send(t, request)
	}
	stored := upload(path, "photo.png", picture)
	stored.expect(t, http.StatusCreated, `"kind":"image"`)
	attachment := authJSON[contract.SessionAttachmentUploadResponse](t, stored).Attachment

	document := []byte("%PDF-1.4\n%%EOF\n")
	paths, err := config.ResolveHomePathsFrom(home)
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(paths.SessionAttachmentsDir, workspace, filepath.Base(path))
	before := attachmentFiles(t, directory)
	for name, data := range map[string][]byte{"report.pdf": document, "photo.jpg": []byte("not a picture\n")} {
		upload(path, name, data).expect(t, http.StatusForbidden, attachmentRefusedCode)
	}
	if after := attachmentFiles(t, directory); !slices.Equal(after, before) {
		t.Fatalf("refused uploads changed the attachment store from %v to %v", before, after)
	}

	// The attachment ID is a hash of the bytes, so only another image is foreign to this session.
	foreign := upload(other, "other.png", phonePNG(t, 3))
	foreign.expect(t, http.StatusCreated, `"kind":"image"`)
	reply := phone.prompt(t, path, map[string]any{
		"message": phoneReplyPrompt, "message_id": "m_foreign", "idempotency_key": "k_foreign",
		"attachments": []any{
			promptAttachment(authJSON[contract.SessionAttachmentUploadResponse](t, foreign).Attachment),
		},
	})
	reply.expect(t, http.StatusForbidden, fieldNotAllowedCode)

	phone.startTurn(t, path, phoneReplyPrompt, "phone_image", promptAttachment(attachment))
	entries := phone.awaitTranscript(t, path, phoneReplyText).Entries
	if !slices.ContainsFunc(entries, func(entry transcript.Entry) bool {
		return entry.Message.Role == "user" &&
			slices.ContainsFunc(entry.Message.Parts, func(part transcript.UIMessagePart) bool {
				return part.MediaType == "image/png" && strings.HasSuffix(part.URL, attachment.ID)
			})
	}) {
		t.Fatalf("the phone prompt was stored without its image: %+v", entries)
	}
	read := phone.request(t, http.MethodGet, path+"/attachments/"+attachment.ID+"/bytes", nil)
	if read.StatusCode != http.StatusOK || !bytes.Equal(read.body, picture) {
		t.Fatalf("image read = HTTP %d with %d bytes, want the uploaded %d bytes",
			read.StatusCode, len(read.body), len(picture))
	}

	// The image rule applies to phones only.
	uploadDesktopAttachment(t, host, path, "report.pdf", document).
		expect(t, http.StatusCreated, "application/pdf")
}

func phonePNG(t *testing.T, width int) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewGray(image.Rect(0, 0, width, 2))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func attachmentForm(t *testing.T, name string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, form.FormDataContentType()
}

func attachmentFiles(t *testing.T, directory string) []string {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func promptAttachment(stored contract.SessionAttachmentPayload) contract.PromptAttachmentRef {
	return contract.PromptAttachmentRef{
		ID: stored.ID, Name: stored.Name, MIMEType: stored.MIMEType, Bytes: stored.Bytes,
		SHA256: stored.SHA256, Kind: stored.Kind, Width: stored.Width, Height: stored.Height,
	}
}

func uploadDesktopAttachment(
	t *testing.T, host daemonAccountFixture, sessionPath, name string, data []byte,
) authReply {
	t.Helper()
	body, contentType := attachmentForm(t, name, data)
	request, err := http.NewRequestWithContext(
		t.Context(), http.MethodPost, "http://localhost"+sessionPath+"/attachments", body,
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", contentType)
	response, err := host.udsClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return authReply{Response: response, body: raw}
}

// assertPhonePermissionAnswers covers the permission half of IT-023. Invariant 18.
func assertPhonePermissionAnswers(t *testing.T, phone *hostedPhone, host daemonAccountFixture, workspace string) {
	t.Helper()
	desktop := func(path string, input any) authReply { return host.uds(t, http.MethodPost, path, input) }
	mobile := func(path string, input any) authReply { return phone.request(t, http.MethodPost, path, input) }
	for _, tc := range []struct {
		name, winner  string
		first, second func(string, any) authReply
	}{
		{"Phone answers first", "device:" + string(phone.device.id), mobile, desktop},
		{"Desktop answers first", session.PendingInteractionActorOperator, desktop, mobile},
	} {
		path := phone.createSession(t, workspace, tc.name)
		phone.startTurn(t, path, phonePermissionPrompt, "phone_permission")
		pending := phone.awaitInteraction(t, path, store.PendingInteractionKindPermission)
		answer := map[string]any{
			"request_id": pending.ProviderRequestID, "turn_id": pending.TurnID, "decision": "allow-once",
		}
		won := tc.first(path+"/approve", answer)
		won.expect(t, http.StatusOK, store.PendingInteractionOutcomeApplied)
		if got := authJSON[contract.SessionApprovalResponse](t, won); got.ResolvedBy != tc.winner {
			t.Fatalf("%s: winner = %q, want %q", tc.name, got.ResolvedBy, tc.winner)
		}
		stored := phone.awaitOutcome(t, path, pending.ProviderRequestID)
		if stored.ResolvedBy != tc.winner || stored.Decision != "allow-once" || stored.ResolvedAt == nil {
			t.Fatalf("%s: stored outcome = %+v", tc.name, stored)
		}

		lost := tc.second(path+"/approve", answer)
		lost.expect(t, http.StatusOK, store.PendingInteractionOutcomeAlreadyResolved)
		late := authJSON[contract.SessionApprovalResponse](t, lost)
		if late.ResolvedBy != tc.winner || late.ResolvedAt == nil || !late.ResolvedAt.Equal(*stored.ResolvedAt) {
			t.Fatalf("%s: late answer = %+v, want the resolution of %s", tc.name, late, tc.winner)
		}
		// A released caller reads only these fields.
		released := authJSON[struct {
			Outcome          string `json:"outcome"`
			InteractionID    string `json:"interaction_id"`
			RequestID        string `json:"request_id"`
			Decision         string `json:"decision"`
			ResolvedDecision string `json:"resolved_decision"`
		}](t, lost)
		if released.InteractionID != pending.InteractionID || released.RequestID != pending.ProviderRequestID ||
			released.Decision != "allow-once" || released.ResolvedDecision != "allow-once" {
			t.Fatalf("%s: released answer shape = %+v", tc.name, released)
		}
	}
}

// assertPhoneClarificationAnswers covers the repeated clarification answer of IT-023. Invariant 18.
func assertPhoneClarificationAnswers(
	t *testing.T, phone *hostedPhone, host daemonAccountFixture, workspace string,
) {
	t.Helper()
	path := phone.createSession(t, workspace, "Phone clarification")
	// A finished turn leaves the agent process attached, so the session can ask.
	phone.startTurn(t, path, phoneReplyPrompt, "phone_clarify")
	phone.awaitTranscript(t, path, phoneReplyText)
	asked := askPhoneClarification(t, host, workspace, filepath.Base(path))
	pending := phone.awaitInteraction(t, path, store.PendingInteractionKindClarify)
	answerPath := path + "/clarifications/" + pending.ProviderRequestID + "/answer"
	won := phone.request(t, http.MethodPost, answerPath, map[string]any{"choice_index": 0})
	won.expect(t, http.StatusOK, store.PendingInteractionOutcomeAnswered)
	winner := "device:" + string(phone.device.id)
	if got := authJSON[contract.ClarifyAnswer](t, won); got.ResolvedBy != winner {
		t.Fatalf("clarification winner = %q, want %q", got.ResolvedBy, winner)
	}
	if err := testutil.Receive(t, "the clarification call returns", 5*time.Second, asked); err != nil {
		t.Fatal(err)
	}
	stored := phone.awaitOutcome(t, path, pending.ProviderRequestID)
	if stored.ResolvedBy != winner || stored.Answer != "Fast" {
		t.Fatalf("stored clarification = %+v, want Fast from %s", stored, winner)
	}
	late := map[string]any{"choice_index": 1}
	for name, reply := range map[string]authReply{
		"phone":   phone.request(t, http.MethodPost, answerPath, late),
		"desktop": host.uds(t, http.MethodPost, answerPath, late),
	} {
		reply.expect(t, http.StatusOK, store.PendingInteractionOutcomeAlreadyResolved)
		if got := authJSON[contract.ClarifyAnswer](t, reply); got.ResolvedBy != winner || got.ResolvedAnswer != "Fast" {
			t.Fatalf("repeated %s answer = %+v, want Fast from %s", name, got, winner)
		}
	}
}

// askPhoneClarification asks for the session and reports when the blocking call returns.
func askPhoneClarification(t *testing.T, host daemonAccountFixture, workspace, sessionID string) <-chan error {
	t.Helper()
	input, err := json.Marshal(map[string]any{"question": "Which path?", "choices": []string{"Fast", "Safe"}})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(contract.ToolInvokeRequest{
		WorkspaceID: workspace, SessionID: sessionID, AgentName: phoneFixtureAgent, Input: input,
	})
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"http://localhost"+computerInvokePath(toolspkg.ToolIDClarify),
		bytes.NewReader(body),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: host.udsClient.Transport, Timeout: 30 * time.Second}
	done := make(chan error, 1)
	go func() {
		response, err := client.Do(request)
		if err != nil {
			done <- err
			return
		}
		raw, err := io.ReadAll(response.Body)
		if closeErr := response.Body.Close(); err == nil {
			err = closeErr
		}
		if err == nil && response.StatusCode != http.StatusOK {
			err = &clarificationCallError{status: response.Status, body: string(raw)}
		}
		done <- err
	}()
	return done
}

type clarificationCallError struct{ status, body string }

func (e *clarificationCallError) Error() string {
	return "clarification call: " + e.status + " " + e.body
}
