package repository

import (
	"fmt"
	"strings"
)

type QueryBuilder struct {
	clauses []string
	args    []any
}

func NewQueryBuilder() *QueryBuilder { return &QueryBuilder{} }
func (q *QueryBuilder) Where(clause string, arg any) *QueryBuilder {
	q.clauses = append(q.clauses, clause)
	q.args = append(q.args, arg)
	return q
}
func (q *QueryBuilder) Build(base string) (string, []any) {
	if len(q.clauses) == 0 {
		return base, q.args
	}
	return base + " WHERE " + strings.Join(q.clauses, " AND "), q.args
}
func Placeholder(index int) string {
	if index < 1 {
		return ""
	}
	return fmt.Sprintf("$%d", index)
}
