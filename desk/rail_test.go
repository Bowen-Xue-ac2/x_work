package desk

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestPinnedRailAndCellWidths(t *testing.T) {
	r := NewRail(true, false)
	for _, width := range []int{40, 72, 90, 138} {
		view := r.Join(strings.Repeat("好", 120)+"\nend", width, 20, true)
		lines := strings.Split(view, "\n")
		if len(lines) != 20 || strings.Contains(view, "Todoist") != (width >= 72) {
			t.Fatal("wrong mode", width)
		}
		for _, line := range lines {
			if ansi.StringWidth(line) != width {
				t.Fatal("width", width, ansi.StringWidth(line))
			}
		}
	}
}
func TestIMERealCursorAtInsertion(t *testing.T) {
	for _, width := range []int{55, 105, 159} {
		s := NewShell(true, true)
		s.prompt = "x_chat / 工作区"
		s.Update(tea.WindowSizeMsg{Width: width, Height: 22})
		s.input.SetValue("测试abc")
		s.input.SetCursor(3)
		v := s.View()
		x := ansi.StringWidth(s.prompt + " > 测试a")
		if v.Cursor == nil || v.Cursor.Position.Y != 20 || v.Cursor.Position.X != x {
			t.Fatal("wrong anchor", width, v.Cursor, x)
		}
		s.input.SetValue(strings.Repeat("中文", 120))
		v = s.View()
		w, _ := Columns(width)
		if v.Cursor == nil || v.Cursor.Position.X >= w {
			t.Fatal("cursor in sidebar")
		}
	}
}
