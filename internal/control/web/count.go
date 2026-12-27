package web

// countNoun writes a count with the right word, such as "1 backup" or "3 backups".
func countNoun(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return formatPlanLimit(count) + " " + many
}
