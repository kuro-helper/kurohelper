package discord

import (
	"fmt"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestMakeChangePageComponentIDs(t *testing.T) {
	// 涵蓋第 98/99 和 100/101 頁，停用的末頁按鈕曾與第 99 頁重複。
	for _, total := range []int{1, 2, 3, 4, 99, 100, 101, 102, 1000} {
		for page := 1; page <= total; page++ {
			row, err := MakeChangePageComponent("查詢遊戲", "erogs", page, total, "cache")
			if err != nil {
				t.Fatal(err)
			}
			seen := make(map[string]bool)
			for _, component := range row.Components {
				button := component.(discordgo.Button)
				id := button.CustomID
				if id == "" || seen[id] {
					t.Fatalf("page %d/%d: empty or duplicate ID %q", page, total, id)
				}
				seen[id] = true

				var target int
				switch button.Label {
				case "⏪":
					if page > 2 {
						target = 1
					}
				case "◀️":
					target = page - 1
				case "▶️":
					if page < total {
						target = page + 1
					}
				case "⏩":
					if page < total-1 {
						target = total
					}
				default:
					if button.Label != fmt.Sprintf("%d/%d", page, total) {
						t.Fatalf("unexpected page label %q", button.Label)
					}
				}
				if button.Disabled != (target == 0) ||
					(target != 0 && id != MakePageCIDV2("查詢遊戲", "erogs", target, "cache", false)) {
					t.Fatalf("page %d/%d: button %+v, want target %d", page, total, button, target)
				}
			}
		}
	}
}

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
