package workspace

import (
	"errors"
	"maps"
	"myagents/internal/protocol"
	"strings"
)

func (h *Host) review(x protocol.Command) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	copy := saved{Read: maps.Clone(h.saved.Read), Notes: append([]protocol.Note(nil), h.saved.Notes...)}
	if x.Op == "resolve" {
		for j, n := range copy.Notes {
			if n.ID == x.NoteID {
				copy.Notes[j].Resolved = x.Value
				return h.save(copy)
			}
		}
		return errors.New("没有找到这条意见")
	}
	for _, f := range h.data.Files {
		if x.Path != f.Path || f.Revision != x.Revision || f.Warning != "" {
			continue
		}
		if x.Op == "read" {
			if x.Value {
				copy.Read[f.Path] = f.Revision
			} else {
				delete(copy.Read, f.Path)
			}
			return h.save(copy)
		}
		if strings.TrimSpace(x.Text) == "" || len(x.Text) > 4096 {
			return errors.New("意见内容不能为空或超过 4 KB")
		}
		if x.Session != "" && h.find(x.Session) == nil {
			return errors.New("会话不属于当前工作区")
		}
		var line protocol.Row
		for _, r := range protocol.Rows(f.Diff) {
			if r.Index == x.Line && x.Line != 0 {
				line = r
				break
			}
		}
		if line.Index != x.Line {
			return errors.New("请选择有效代码行")
		}
		n := protocol.Note{ID: protocol.ID(), Session: x.Session, Path: f.Path, Revision: f.Revision, Line: x.Line, Quote: clip(line.Body, 320), Location: line.Location(), Text: x.Text}
		copy.Notes = append([]protocol.Note{n}, copy.Notes...)
		return h.save(copy)
	}
	return errors.New("差异已经变化，请重新查看后再操作")
}
