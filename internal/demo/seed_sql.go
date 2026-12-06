package demo

import (
	_ "embed"
	"fmt"
	"strings"
)

//go:embed seed_template.sql
var seedTemplateSQL string

// SeedSQLForUsers returns the SQL to seed specific demo users.
func SeedSQLForUsers(userNums []int) string {
	var sql strings.Builder
	template := SeedTemplate()

	for _, userNum := range userNums {
		sql.WriteString(GenerateSeedForUser(template, userNum))
	}

	return sql.String()
}

// GenerateSeedForUser adapts the template for a specific demo user number.
func GenerateSeedForUser(template string, userNum int) string {
	n := fmt.Sprintf("%d", userNum)

	result := strings.ReplaceAll(template, "demo@example.com", fmt.Sprintf("demo%s@example.com", n))
	result = strings.ReplaceAll(result, "'acme'", fmt.Sprintf("'demo%s'", n))
	result = strings.ReplaceAll(result, "tenant_acme", fmt.Sprintf("tenant_demo%s", n))
	result = strings.ReplaceAll(result, "Acme Corporation", fmt.Sprintf("Demo Company %s", n))
	result = strings.ReplaceAll(result, "info@acme.example.com", fmt.Sprintf("info@demo%s.example.com", n))

	result = strings.ReplaceAll(result, "a0000000-0000-0000-0000-", fmt.Sprintf("a0000000-0000-0000-000%s-", n))
	result = strings.ReplaceAll(result, "b0000000-0000-0000-0000-", fmt.Sprintf("b0000000-0000-0000-000%s-", n))
	result = strings.ReplaceAll(result, "d0000000-0000-0000-", fmt.Sprintf("d%s000000-0000-0000-", n))

	return result
}

// SeedTemplate returns the base SQL template for one demo user.
func SeedTemplate() string {
	return seedTemplateSQL
}
