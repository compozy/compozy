package tools

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"slices"
	"sync"
)

type streamHasher struct {
	h   hash.Hash
	buf [256]byte
}

func newStreamHasher() streamHasher {
	return streamHasher{h: sha256.New()}
}

func (s *streamHasher) writeByte(b byte) {
	s.buf[0] = b
	_, _ = s.h.Write(s.buf[:1])
}

func (s *streamHasher) writeBool(v bool) {
	if v {
		s.writeByte(1)
		return
	}
	s.writeByte(0)
}

func (s *streamHasher) writeInt64(v int64) {
	binary.LittleEndian.PutUint64(s.buf[:8], uint64(v))
	_, _ = s.h.Write(s.buf[:8])
}

func (s *streamHasher) writeString(str string) {
	s.writeInt64(int64(len(str)))
	for len(str) > 0 {
		n := copy(s.buf[:], str)
		_, _ = s.h.Write(s.buf[:n])
		str = str[n:]
	}
}

func (s *streamHasher) writeBytes(p []byte) {
	s.writeInt64(int64(len(p)))
	if len(p) > 0 {
		_, _ = s.h.Write(p)
	}
}

func (s *streamHasher) writeStrings(values []string) {
	s.writeInt64(int64(len(values)))
	for _, value := range values {
		s.writeString(value)
	}
}

func (s *streamHasher) writeToolIDs(values []ToolID) {
	s.writeInt64(int64(len(values)))
	for _, value := range values {
		s.writeString(string(value))
	}
}

func (s *streamHasher) writeToolsetIDs(values []ToolsetID) {
	s.writeInt64(int64(len(values)))
	for _, value := range values {
		s.writeString(string(value))
	}
}

func (s *streamHasher) writeToolPatterns(values []ToolPattern) {
	s.writeInt64(int64(len(values)))
	for _, value := range values {
		s.writeString(value.String())
	}
}

func (s *streamHasher) writeSourceGrants(grants []SourceGrant) {
	s.writeInt64(int64(len(grants)))
	for _, grant := range grants {
		s.writeString(string(grant.Kind))
		s.writeString(grant.Owner)
		s.writeString(grant.ResourceID)
	}
}

func (s *streamHasher) writeScope(scope Scope) {
	s.writeString(scope.ProfileID)
	s.writeString(scope.WorkspaceID)
	s.writeString(scope.AgentName)
	s.writeString(scope.SessionID)
	s.writeString(scope.RunID)
	s.writeString(scope.ActorKind)
	s.writeInt64(scope.Generation)
	s.writeBool(scope.Operator)
	s.writeBool(scope.AllProfiles)
	s.writeBool(scope.ProfileSwitchAuthorized)
}

func (s *streamHasher) writeAvailability(a Availability) {
	var flags byte
	if a.Registered {
		flags |= 1 << 0
	}
	if a.Enabled {
		flags |= 1 << 1
	}
	if a.Available {
		flags |= 1 << 2
	}
	if a.Authorized {
		flags |= 1 << 3
	}
	if a.Executable {
		flags |= 1 << 4
	}
	if a.Conflicted {
		flags |= 1 << 5
	}
	s.writeByte(flags)
	s.writeInt64(int64(len(a.ReasonCodes)))
	for _, code := range a.ReasonCodes {
		s.writeString(string(code))
	}
}

func (s *streamHasher) writeSourceRef(ref SourceRef) {
	s.writeString(string(ref.Kind))
	s.writeString(ref.Owner)
	s.writeString(ref.RawServerName)
	s.writeString(ref.RawToolName)
	s.writeString(ref.Scope)
	s.writeString(ref.ProfileID)
	s.writeString(ref.WorkspaceID)
	s.writeString(ref.ResourceID)
	s.writeString(ref.ResourceVersion)
}

func (s *streamHasher) sum() [sha256.Size]byte {
	var out [sha256.Size]byte
	s.h.Sum(out[:0])
	return out
}

func hashPolicyInputs(inputs PolicyInputs) [sha256.Size]byte {
	h := newStreamHasher()
	writePolicyInputsHash(&h, inputs)
	return h.sum()
}

func writePolicyInputsHash(h *streamHasher, inputs PolicyInputs) {
	h.writeInt64(int64(len(inputs.SessionToolGrants)))
	for _, grant := range inputs.SessionToolGrants {
		h.writeString(grant.Publisher)
		h.writeString(grant.Pattern)
	}
	writeBoolMapHash(h, inputs.MCPReadOnlyTools)
	// Nil vs non-nil empty MCPResourceNames changes sessionAllowsMCP behavior.
	h.writeBool(inputs.MCPResourceNames != nil)
	writeStringMapHash(h, inputs.MCPResourceNames)
	h.writeBool(inputs.AlwaysOnLineage)
	if inputs.CheckIn == nil {
		h.writeBool(false)
	} else {
		h.writeBool(true)
		h.writeBool(inputs.CheckIn.AuthorityApproved)
		h.writeBool(inputs.CheckIn.NoMainSession)
		h.writeBool(inputs.CheckIn.Disabled)
		h.writeString(inputs.CheckIn.OccurrenceID)
		h.writeString(inputs.CheckIn.InstanceID)
		h.writeStrings(inputs.CheckIn.AllowWrites)
		h.writeInt64(int64(inputs.CheckIn.MaxToolCalls))
		h.writeInt64(int64(inputs.CheckIn.MaxWriteCalls))
	}
	h.writeBool(inputs.ToolsDisabled)
	h.writeString(string(inputs.SystemPermissionMode))
	h.writeString(string(inputs.ExternalDefault))
	h.writeBool(inputs.ApprovalAvailable)
	h.writeSourceGrants(inputs.TrustedSources)
	h.writeSourceGrants(inputs.AllowSources)
	h.writeToolPatterns(inputs.AllowTools)
	h.writeToolsetIDs(inputs.AllowToolsets)
	h.writeToolPatterns(inputs.DenyTools)
	h.writeBool(inputs.Agent.Enforced)
	h.writeToolPatterns(inputs.Agent.Tools)
	h.writeToolsetIDs(inputs.Agent.Toolsets)
	h.writeToolPatterns(inputs.Agent.DenyTools)
	h.writeBool(inputs.Session.Enforced)
	h.writeStrings(inputs.Session.MCPServers)
	h.writeBool(inputs.Session.MCPByServer)
	h.writeBool(inputs.Session.ExtensionsInherit)
	if inputs.Session.projectionDigest != [sha256.Size]byte{} {
		h.writeBool(true)
		h.writeBytes(inputs.Session.projectionDigest[:])
	} else {
		h.writeBool(false)
		h.writeToolIDs(inputs.Session.Tools)
	}
}

func hashSessionToolPolicy(policy SessionToolPolicy) [sha256.Size]byte {
	h := newStreamHasher()
	h.writeBool(policy.Enforced)
	h.writeToolIDs(policy.Tools)
	h.writeStrings(policy.MCPServers)
	h.writeBool(policy.MCPByServer)
	h.writeBool(policy.ExtensionsInherit)
	return h.sum()
}

// StampSessionToolPolicyDigest precomputes the structural digest of policy for fast policy fingerprinting.
func StampSessionToolPolicyDigest(policy *SessionToolPolicy) {
	if policy == nil {
		return
	}
	policy.projectionDigest = hashSessionToolPolicy(*policy)
}

func hashMCPReadOnlyOverrides(overrides map[string]bool) [sha256.Size]byte {
	if len(overrides) == 0 {
		return [sha256.Size]byte{}
	}
	keys := make([]string, 0, len(overrides))
	for key, approved := range overrides {
		if approved {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return [sha256.Size]byte{}
	}
	slices.Sort(keys)
	h := newStreamHasher()
	h.writeStrings(keys)
	return h.sum()
}

func writeBoolMapHash(h *streamHasher, m map[string]bool) {
	if len(m) == 0 {
		h.writeInt64(0)
		return
	}
	if len(m) == 1 {
		h.writeInt64(1)
		for k, v := range m {
			h.writeString(k)
			h.writeBool(v)
		}
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	h.writeInt64(int64(len(keys)))
	for _, k := range keys {
		h.writeString(k)
		h.writeBool(m[k])
	}
}

func writeStringMapHash(h *streamHasher, m map[string]string) {
	if len(m) == 0 {
		h.writeInt64(0)
		return
	}
	if len(m) == 1 {
		h.writeInt64(1)
		for k, v := range m {
			h.writeString(k)
			h.writeString(v)
		}
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	h.writeInt64(int64(len(keys)))
	for _, k := range keys {
		h.writeString(k)
		h.writeString(m[k])
	}
}

var toolViewDigestBufPool = sync.Pool{
	New: func() any { return bytes.NewBuffer(make([]byte, 0, 4096)) },
}

// DigestToolViews computes the hex SHA-256 of MarshalToolViews(views) without buffering the full array.
func DigestToolViews(views []ToolView) (string, error) {
	if views == nil {
		sum := sha256.Sum256([]byte("null"))
		return hex.EncodeToString(sum[:]), nil
	}
	if len(views) == 0 {
		sum := sha256.Sum256([]byte("[]"))
		return hex.EncodeToString(sum[:]), nil
	}
	type viewJSON struct {
		Descriptor descriptorJSON `json:"descriptor"`
		*ToolView
	}
	buf := toolViewDigestBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= 64*1024 {
			buf.Reset()
			toolViewDigestBufPool.Put(buf)
		}
	}()
	enc := json.NewEncoder(buf)
	hasher := sha256.New()
	_, _ = hasher.Write([]byte{'['})
	comma := []byte{','}
	for i := range views {
		if i > 0 {
			_, _ = hasher.Write(comma)
		}
		buf.Reset()
		if err := enc.Encode(viewJSON{Descriptor: views[i].Descriptor.jsonValue(), ToolView: &views[i]}); err != nil {
			return "", fmt.Errorf("tools: encode tool views: %w", err)
		}
		encoded := buf.Bytes()
		if len(encoded) > 0 && encoded[len(encoded)-1] == '\n' {
			encoded = encoded[:len(encoded)-1]
		}
		_, _ = hasher.Write(encoded)
	}
	_, _ = hasher.Write([]byte{']'})
	var sum [sha256.Size]byte
	hasher.Sum(sum[:0])
	return hex.EncodeToString(sum[:]), nil
}
