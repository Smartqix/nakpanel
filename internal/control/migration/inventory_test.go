package migration

import (
	"fmt"
	"strings"
	"testing"
)

func TestMigrationRejectsPartialAndExcessiveBatches(t *testing.T) {
	const prefix = `{"metadata":{"command":"php_get_vhost_versions","result":1,"version":1},"data":{"versions":[`
	var rows []string
	for i := 0; i < 101; i++ {
		rows = append(rows, fmt.Sprintf(`{"vhost":"host-%d.test","version":"ea-php84","is_suspended":0}`, i))
	}
	for _, count := range []int{100, 101} {
		parsed, err := Parse("cPanel", []byte(prefix+strings.Join(rows[:count], ",")+"]}}"))
		if count == 100 && (err != nil || len(parsed.Rows) != 100) {
			t.Fatal("valid batch rejected", err)
		}
		if count == 101 && (err == nil || len(parsed.Rows) != 0) {
			t.Fatal("partial batch accepted")
		}
	}
}
