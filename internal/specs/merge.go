package specs

// Merge folds prev's negotiated contract rates into next, per model, so a
// fresh fetch never clobbers a rate this package has no way to source
// itself. A model prev did not know, or knew with no contract rate, is left
// exactly as next observed it. prev may be nil (no prior document).
func Merge(prev, next *Document) *Document {
	if prev == nil {
		return next
	}
	for id, entry := range next.Model {
		prevEntry, ok := prev.Model[id]
		if !ok || prevEntry.Price.Contract == nil {
			continue
		}
		entry.Price.Contract = prevEntry.Price.Contract
		next.Model[id] = entry
	}
	return next
}
