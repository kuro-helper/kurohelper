package utils

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestMakeSelectMenuComponentLabels(t *testing.T) {
	title := strings.Repeat("遊", 96)
	items := []SelectMenuItem{
		{Title: "  通常版  ", ID: "e1"},
		{Title: title + " (ADV)", ID: "e2"},
		{Title: "", ID: "v3"},
		{Title: " \t　", ID: "v4"},
		{Title: strings.Repeat("遊", 99) + "🎮", ID: "v5"},
		{Title: strings.Repeat("🎮", 101), ID: "v6"},
	}
	want := []string{
		"通常版",
		title + " (A…",
		"未命名",
		"未命名",
		strings.Repeat("遊", 99) + "🎮",
		strings.Repeat("🎮", 99) + "…",
	}

	row := MakeSelectMenuComponent(items, "查詢遊戲", "erogs", "cache", "選擇遊戲查看詳細")
	options := row.Components[0].(discordgo.SelectMenu).Options
	if len(options) != len(want) {
		t.Fatalf("got %d options, want %d", len(options), len(want))
	}
	for i, opt := range options {
		if opt.Label != want[i] || opt.Value != items[i].ID {
			t.Errorf("option %d: got (%q, %q), want (%q, %q)", i, opt.Label, opt.Value, want[i], items[i].ID)
		}
	}
}
