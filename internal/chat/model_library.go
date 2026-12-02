package chat

import (
	"slices"

	"sable/internal/protocol"
	"sable/internal/services/settings"
)

// Keep the same ordering for keyboard navigation and the visible rows.
func (ch *Chat) libraryModels(query string) (visible []protocol.ModelInfo, hidden int) {
	models := matchingModels(ch.models, query)
	s := &ch.modelSelector
	p := ch.modelLibrary()
	if s.category == "最近使用" {
		var recent []protocol.ModelInfo
		for _, id := range p.Recent {
			for _, m := range models {
				if m.ID == id {
					recent = append(recent, m)
					break
				}
			}
		}
		models = recent
	}
	for _, m := range models {
		switch s.category {
		case "", "全部", "最近使用":
		case "收藏":
			if !slices.Contains(p.Favorites, m.ID) {
				continue
			}
		default:
			if s.category != "服务商 · "+m.Provider {
				continue
			}
		}
		if slices.Contains(p.Hidden, m.ID) {
			hidden++
			if !s.showHidden {
				continue
			}
		}
		visible = append(visible, m)
	}
	return visible, hidden
}
func (ch *Chat) modelLibrary() settings.ModelLibrary {
	if ch.ReadModelLibrary != nil {
		return ch.ReadModelLibrary()
	}
	return settings.ModelLibrary{}
}
func toggleModelID(ids []string, id string) []string {
	ids = slices.Clone(ids)
	if i := slices.Index(ids, id); i >= 0 {
		return slices.Delete(ids, i, i+1)
	}
	return append(ids, id)
}
func (ch *Chat) recordAcceptedModel(id string) {
	if ch.SaveModelLibrary == nil || id == "" {
		return
	}
	p := ch.modelLibrary()
	if len(p.Recent) > 0 && p.Recent[0] == id {
		return
	}
	recent := []string{id}
	for _, old := range p.Recent {
		if old != id && len(recent) < 10 {
			recent = append(recent, old)
		}
	}
	p.Recent = recent
	ch.SaveModelLibrary(p)
}
