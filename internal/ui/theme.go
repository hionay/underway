package ui

import (
	"fmt"
	"image/color"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/list"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/hionay/underway/internal/plan"
)

// hex is c as #rrggbb, the form Glamour's style config takes.
func hex(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// palette is a Kanagawa variant: dragon on a dark terminal, lotus on a light one.
type palette struct {
	bg, fg, dim, subtle, accent, blue, green, red, yellow, aqua, violet color.Color
}

var (
	dragon = palette{
		bg: lipgloss.Color("#181616"), fg: lipgloss.Color("#c5c9c5"), dim: lipgloss.Color("#737c73"), subtle: lipgloss.Color("#393836"), accent: lipgloss.Color("#ffa066"),
		blue: lipgloss.Color("#8ba4b0"), green: lipgloss.Color("#87a987"), red: lipgloss.Color("#c4746e"),
		yellow: lipgloss.Color("#c4b28a"), aqua: lipgloss.Color("#8ea4a2"), violet: lipgloss.Color("#8992a7"),
	}
	lotus = palette{
		bg: lipgloss.Color("#f2ecbc"), fg: lipgloss.Color("#545464"), dim: lipgloss.Color("#716e61"), subtle: lipgloss.Color("#c9cbd1"), accent: lipgloss.Color("#cc6d00"),
		blue: lipgloss.Color("#4d699b"), green: lipgloss.Color("#6f894e"), red: lipgloss.Color("#c84053"),
		yellow: lipgloss.Color("#77713f"), aqua: lipgloss.Color("#597b75"), violet: lipgloss.Color("#624c83"),
	}

	bold                                           = lipgloss.NewStyle().Bold(true)
	faint, green, red, yellow, cyan, magenta, blue lipgloss.Style
	strong, keyStyle                               lipgloss.Style
	needStyle, statusStyle                         map[string]lipgloss.Style
	popupStyle                                     lipgloss.Style
	stateMark                                      map[string]string
)

func init() { setTheme(dragon) }

// setTheme points the row styles at p. Styles are package state: there is one terminal.
func setTheme(p palette) {
	fg := func(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	faint, green, red, yellow, cyan, magenta, blue = fg(p.dim), fg(p.green), fg(p.red), fg(p.yellow), fg(p.aqua), fg(p.violet), fg(p.blue)
	strong, keyStyle = fg(p.fg).Bold(true), fg(p.blue).Bold(true)
	popupStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(p.accent).Padding(0, 1)
	needStyle = map[string]lipgloss.Style{
		"fix front matter": red, "ci failed": red, "changes requested": yellow, "agent asks": yellow, "hand over": yellow, "no log line": yellow, "finish": green, "run": green,
	}
	statusStyle = map[string]lipgloss.Style{"active": green, "ready": cyan, plan.Invalid: red}
	stateMark = map[string]string{"OPEN": green.Render("●"), "MERGED": magenta.Render("✓"), "CLOSED": red.Render("✕")}
}

// listStyles keeps the filter input's look; the list's own chrome is never drawn.
func (p palette) listStyles(dark bool) list.Styles {
	s := list.DefaultStyles(dark)
	s.Filter.Cursor.Color = p.fg
	s.Filter.Focused.Prompt = s.Filter.Focused.Prompt.Foreground(p.yellow)
	s.Filter.Blurred.Prompt = s.Filter.Focused.Prompt
	return s
}

func (p palette) itemStyles(dark bool) list.DefaultItemStyles {
	s := list.NewDefaultItemStyles(dark)
	s.NormalTitle = s.NormalTitle.Foreground(p.fg)
	s.NormalDesc = s.NormalDesc.Foreground(p.dim)
	s.SelectedTitle = s.SelectedTitle.Foreground(p.accent).BorderForeground(p.accent)
	s.SelectedDesc = s.SelectedDesc.Foreground(p.accent).BorderForeground(p.accent)
	s.DimmedTitle = s.DimmedTitle.Foreground(p.dim)
	s.DimmedDesc = s.DimmedDesc.Foreground(p.dim)
	return s
}

// form ignores huh's own dark guess: forms open after detection and never see the reply.
func (p palette) form(bool) *huh.Styles {
	t := huh.ThemeBase(true)
	f := &t.Focused
	f.Base = f.Base.BorderForeground(p.dim)
	f.Card = f.Base
	f.Title = f.Title.Foreground(p.blue)
	f.NoteTitle = f.NoteTitle.Foreground(p.blue)
	f.Directory = f.Directory.Foreground(p.blue)
	f.File = f.File.Foreground(p.fg)
	f.Description = f.Description.Foreground(p.dim)
	f.ErrorIndicator = f.ErrorIndicator.Foreground(p.red)
	f.ErrorMessage = f.ErrorMessage.Foreground(p.red)
	f.SelectSelector = f.SelectSelector.Foreground(p.violet)
	f.NextIndicator = f.NextIndicator.Foreground(p.violet)
	f.PrevIndicator = f.PrevIndicator.Foreground(p.violet)
	f.Option = f.Option.Foreground(p.fg)
	f.MultiSelectSelector = f.MultiSelectSelector.Foreground(p.violet)
	f.SelectedOption = f.SelectedOption.Foreground(p.green)
	f.SelectedPrefix = f.SelectedPrefix.Foreground(p.green)
	f.UnselectedPrefix = f.UnselectedPrefix.Foreground(p.fg)
	f.UnselectedOption = f.UnselectedOption.Foreground(p.fg)
	f.FocusedButton = f.FocusedButton.Foreground(p.bg).Background(p.blue)
	f.BlurredButton = f.BlurredButton.Foreground(p.fg).Background(p.subtle)
	f.TextInput.Cursor = f.TextInput.Cursor.Foreground(p.fg)
	f.TextInput.Placeholder = f.TextInput.Placeholder.Foreground(p.dim)
	f.TextInput.Prompt = f.TextInput.Prompt.Foreground(p.violet)
	f.TextInput.Text = f.TextInput.Text.Foreground(p.fg)

	t.Blurred = t.Focused
	t.Blurred.Base = t.Blurred.Base.BorderStyle(lipgloss.HiddenBorder())
	t.Blurred.Card = t.Blurred.Base

	t.Help = p.help()
	return t
}

func (p palette) help() help.Styles {
	key, desc, sep := lipgloss.NewStyle().Foreground(p.blue).Bold(true), lipgloss.NewStyle().Foreground(p.dim), lipgloss.NewStyle().Foreground(p.subtle)
	return help.Styles{Ellipsis: sep, ShortKey: key, ShortDesc: desc, ShortSeparator: sep, FullKey: key, FullDesc: desc, FullSeparator: sep}
}
