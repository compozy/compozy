package config

import (
	_ "embed"
	"encoding/json/v2"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"sync"
)

const agentAvatarCharacter = "character"

//go:embed agent_looks.gen.json
var agentLookData []byte

type agentLookCatalog struct {
	colors        map[string]string
	bodies        []string
	defaultBodies []string
}

var agentLooks = sync.OnceValue(func() agentLookCatalog {
	var data struct {
		Characters []struct {
			ID       string `json:"id"`
			Color    string `json:"color"`
			Reserved bool   `json:"reserved"`
		} `json:"characters"`
		Bodies []struct {
			ID string `json:"id"`
		} `json:"bodies"`
		DefaultBodies []string `json:"default_body_ids_v1"`
	}
	// The generator owns these immutable bytes. No user file can change the catalog.
	if err := json.Unmarshal(agentLookData, &data); err != nil {
		panic("invariant: invalid embedded agent catalog: " + err.Error())
	}
	catalog := agentLookCatalog{colors: make(map[string]string), defaultBodies: data.DefaultBodies}
	for _, head := range data.Characters {
		if !head.Reserved {
			catalog.colors[head.ID] = head.Color
		}
	}
	for _, body := range data.Bodies {
		catalog.bodies = append(catalog.bodies, body.ID)
	}
	if len(catalog.colors) == 0 || len(catalog.bodies) == 0 || len(catalog.defaultBodies) == 0 {
		panic("invariant: incomplete embedded agent catalog")
	}
	return catalog
})

// AgentCharacterColor returns the catalog color of a selectable character.
func AgentCharacterColor(id string) string {
	return agentLooks().colors[id]
}

func defaultAgentBody(name string) map[string]any {
	ids := agentLooks().defaultBodies
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(name))
	return map[string]any{"id": ids[uint64(hash.Sum32())%uint64(len(ids))]}
}

func validAgentBody(value any) bool {
	body, ok := value.(map[string]any)
	return ok && slices.Contains(agentLooks().bodies, agentAppearanceString(body["id"])) && validOptionalColor(body)
}

func validOptionalColor(part map[string]any) bool {
	color, present := part["color"]
	return !present || agentColorPattern.MatchString(agentAppearanceString(color))
}

// DuplicateAgentAppearance copies supported parts without saving a body derived from the source name.
func DuplicateAgentAppearance(name, kind string, saved map[string]any) map[string]any {
	look := CloneAgentAppearance(saved)
	body := look["body"]
	delete(look, "body")
	if ValidateAgentAppearance(look) != nil {
		look = nil
	}
	if kind == AgentKindAlwaysOn && validAgentBody(body) {
		if look == nil {
			look = (AgentDef{Name: name}).defaultAppearance()
		}
		look["body"] = body
	}
	return look
}

// NewAgentAppearance picks a least-used character in the target profile. The caller saves the choice once.
func NewAgentAppearance(kind string, agents []AgentDef) map[string]any {
	catalog := agentLooks()
	uses := make(map[string]int)
	for i := range agents {
		look := agents[i].Appearance
		if look[appearanceAvatarKey] == agentAvatarCharacter && validateAgentHead(look, lucideIcons()) == nil {
			uses[agentAppearanceString(look["character"])]++
		}
	}
	fewest := len(agents) + 1
	var candidates []string
	for id := range catalog.colors {
		if uses[id] < fewest {
			fewest = uses[id]
			candidates = candidates[:0]
		}
		if uses[id] == fewest {
			candidates = append(candidates, id)
		}
	}
	look := map[string]any{
		appearanceVersionKey: 1,
		appearanceAvatarKey:  agentAvatarCharacter,
		"character":          pickAgentLookID(candidates),
	}
	if kind == AgentKindAlwaysOn {
		look["body"] = map[string]any{"id": pickAgentLookID(catalog.bodies)}
	}
	return look
}

func pickAgentLookID(ids []string) string {
	// #nosec G404 -- This choice affects only the drawing.
	return ids[rand.IntN(len(ids))]
}
