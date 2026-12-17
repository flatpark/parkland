package core

// UITexts lists the English texts core itself hands to the page for t():
// the spawn levels' exposes, the completion labels of the filesystem row,
// and the labels of rows the catalogue has no entry for.
func UITexts() []string {
	out := []string{labelHomePath, labelHostPath, labelA11yBus, labelPolicy}
	for _, l := range Levels {
		out = append(out, l.Exposes)
	}
	return out
}
