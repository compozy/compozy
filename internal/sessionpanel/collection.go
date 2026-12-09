package sessionpanel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/cmdpalette"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
)

func applyCollection(
	tree *extensionprotocol.Panel,
	collection *cmdpalette.ViewCollection,
) (*extensionprotocol.Panel, error) {
	wire, err := json.Marshal(tree)
	if err != nil {
		return nil, err
	}
	var result extensionprotocol.Panel
	if err := json.Unmarshal(wire, &result); err != nil {
		return nil, err
	}
	var target *extensionprotocol.PanelBlock
	matches := 0
	walkPanel(&result, func(block *extensionprotocol.PanelBlock) bool {
		if block.ID == collection.Block {
			target = block
			matches++
		}
		return matches < 2
	})
	if matches != 1 {
		return nil, fmt.Errorf("collection.block: expected one block with id %q", collection.Block)
	}
	switch target.Type {
	case feedBlockType:
		err = updateFeed(target, collection)
	case "list":
		err = updateList(target, collection)
	default:
		err = fmt.Errorf("collection.block: %q is not a feed or list", collection.Block)
	}
	return &result, err
}

func updateFeed(block *extensionprotocol.PanelBlock, update *cmdpalette.ViewCollection) error {
	items, err := decodeCollectionItems[extensionprotocol.PanelItem](update.Items)
	if err != nil {
		return err
	}
	block.Items, err = updateItems(block.Items, items, update, func(item extensionprotocol.PanelItem, index int) int64 {
		if item.Number != nil {
			return *item.Number
		}
		return block.Window.First + int64(index)
	})
	if err != nil {
		return err
	}
	if update.FirstSeq != nil {
		block.Window.First = *update.FirstSeq
	}
	if update.LastSeq != nil {
		block.Window.Last = *update.LastSeq
	}
	return nil
}

func updateList(block *extensionprotocol.PanelBlock, update *cmdpalette.ViewCollection) error {
	if len(block.Groups) != 1 {
		return fmt.Errorf("collection.block: list updates require a single group")
	}
	items, err := decodeCollectionItems[extensionprotocol.PanelRow](update.Items)
	if err != nil {
		return err
	}
	group := &block.Groups[0]
	group.Rows, err = updateItems(group.Rows, items, update, func(_ extensionprotocol.PanelRow, i int) int64 {
		return int64(i)
	})
	return err
}

func decodeCollectionItems[T any](items []json.RawMessage) ([]T, error) {
	result := make([]T, len(items))
	for i, item := range items {
		item = bytes.TrimSpace(item)
		if len(item) == 0 || item[0] != '{' {
			return nil, fmt.Errorf("collection.items[%d]: expected an object", i)
		}
		if err := json.Unmarshal(item, &result[i]); err != nil {
			return nil, fmt.Errorf("collection.items[%d]: %w", i, err)
		}
	}
	return result, nil
}

func updateItems[T any](
	old, items []T, update *cmdpalette.ViewCollection, sequence func(T, int) int64,
) ([]T, error) {
	switch update.Op {
	case cmdpalette.ViewCollectionReset:
		return items, nil
	case cmdpalette.ViewCollectionAppend:
		return append(old, items...), nil
	case cmdpalette.ViewCollectionPrepend:
		return append(items, old...), nil
	case cmdpalette.ViewCollectionReplaceRange:
		start, end := len(old), len(old)
		for i, item := range old {
			seq := sequence(item, i)
			if seq >= *update.FirstSeq {
				start = min(start, i)
			}
			if seq > *update.LastSeq {
				end = i
				break
			}
		}
		return slices.Replace(old, start, end, items...), nil
	default:
		return nil, fmt.Errorf("collection.op: unknown operation %q", update.Op)
	}
}
