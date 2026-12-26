package protocol

import (
	"fmt"
	"strconv"
	"strings"
)

func Rows(diff string) []Row {
	var rows []Row
	left, right := 0, 0
	active := false
	for j, l := range strings.Split(strings.TrimSuffix(diff, "\n"), "\n") {
		if l == "" {
			continue
		}
		if strings.HasPrefix(l, "@@ ") {
			fields := strings.Fields(l)
			if len(fields) < 4 {
				continue
			}
			a, err1 := strconv.Atoi(strings.Split(strings.TrimPrefix(fields[1], "-"), ",")[0])
			b, err2 := strconv.Atoi(strings.Split(strings.TrimPrefix(fields[2], "+"), ",")[0])
			active = err1 == nil && err2 == nil
			left, right = a, b
			rows = append(rows, Row{Body: l, Sign: "@"})
			continue
		}
		if !active {
			continue
		}
		r := Row{Body: l[1:], Index: j + 1, Sign: l[:1]}
		switch l[0] {
		case '+':
			r.New = right
			right++
		case '-':
			r.Old = left
			left++
		case ' ':
			r.Old = left
			r.New = right
			left++
			right++
		default:
			continue
		}
		rows = append(rows, r)
	}
	return rows
}
func (r Row) Location() string {
	if r.New > 0 {
		return fmt.Sprintf("第 %d 行", r.New)
	}
	if r.Old > 0 {
		return fmt.Sprintf("原第 %d 行", r.Old)
	}
	return "整个文件"
}
func (n Note) Draft() string {
	quote := ""
	if n.Line != 0 {
		quote = "「" + strings.TrimSpace(n.Quote) + "」"
	}
	return fmt.Sprintf("[%s · %s] %s%s", n.Path, n.Location, quote, n.Text)
}
