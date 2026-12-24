package credit
func Total(ids []string) int {
	seen := make(map[string]bool)
	for _, id := range ids { seen[id] = true }
	return len(seen) * 100
}
