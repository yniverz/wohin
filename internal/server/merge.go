package server

import (
	"fmt"
)

const stockInstructions = `

Loose stock ("many"): things nobody counts – e.g. the cinch cables in the cinch box – are one entry per type and box
with bulk=true; taking one is not tracked. Cables or parts that belong to a device stay single items (accessories).
To tidy up, merge_entry folds an entry into another (photos and codes move over, pieces add up, an emptied type is
deleted) – show the user the list of merges first.`

func init() {
	tools = append(tools, map[string]any{"name": "merge_entry",
		"description": "Fold item `entry` into item `into` and delete it: `into` keeps its name, type and place; photos, codes (the merged item's code becomes an extra code, so printed labels still lead there) and notes move over, the pieces add up (loose stock stays loose stock). The merged item's type is deleted when no items are left (keep_type=true to keep it). Only loose things: no uses, loans or accessories. Ask the user first.",
		"inputSchema": obj(map[string]any{"entry": ref, "into": ref, "keep_type": map[string]any{"type": "boolean"}}, "entry", "into")})
}

func (s *Server) mcpMerge(a args, who string) (map[string]any, error) {
	src, err := s.resolve(a, "entry")
	if err != nil {
		return nil, err
	}
	dst, err := s.resolve(a, "into")
	if err != nil {
		return nil, err
	}
	keep, _ := a["keep_type"].(bool)
	res, err := s.st.MergeEntry(src, dst, !keep, who)
	if err != nil {
		return nil, err
	}
	qty := "1"
	if res.Into.Bulk {
		qty = "many"
	} else if res.Into.Quantity != nil {
		qty = fmt.Sprint(*res.Into.Quantity)
	}
	msg := fmt.Sprintf("merged #%d into %q (#%d, now %s); %d photos and %d codes moved", src, res.Into.Name, dst, qty, res.Photos, res.Codes)
	if res.TypeDeleted != "" {
		msg += fmt.Sprintf("; type %q deleted (no items left)", res.TypeDeleted)
	}
	return textResult(msg, false), nil
}
