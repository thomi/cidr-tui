// Package main implements cidr-tui, a terminal UI for network engineers.
// Features include CIDR parsing (IPv4/IPv6), host and usable-range calculation,
// calculation history, VLSM allocation, a text network tree view, and CSV export.
package main

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Lipgloss styles for the title bar, success/error feedback, help line, and bordered panels.
var (
	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("63")).Padding(0, 1)
	validStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	helpStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Italic(true)
	borderStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("238")).Padding(1, 2)
	selectedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("212")).Bold(true)
)

// maxHistory is the maximum number of entries retained in the history ring.
const maxHistory = 30

// View identifies the active screen in the TUI.
type View int

const (
	ViewMain        View = iota // Calculator: CIDR input and network breakdown
	ViewSubnetSplit             // List view for subnet split results (prefix entered on main input)
	ViewVLSM                    // Variable-length subnet planning: queue prefixes, then allocate
	ViewHistory                 // Browse recently calculated networks
	ViewHelp                    // Help screen
)

// model is the Bubble Tea application state.
type model struct {
	input       textinput.Model // Primary CIDR/IP input on the main screen
	mainInfo    *CIDRInfo       // Latest successful calculation
	subnets     []CIDRInfo      // Output of VLSM allocation (also used for split list display)
	vlsmAlloc   []CIDRInfo      // Queued prefix lengths before VLSM allocation (Prefix field only)
	history     []CIDRInfo      // Newest-first history ring (max maxHistory entries)
	currentView View
	list        list.Model      // Selectable list for split, VLSM results, and history
	vlsmInput   textinput.Model // Prefix entry while in ViewVLSM
	width       int
	height      int
	err         error  // Last validation or operation error
	status      string // Transient user feedback (copy, export path, etc.)
}

// initialModel returns the default TUI state with focused inputs and an empty results list.
func initialModel() model {
	ti := textinput.New()
	ti.Placeholder = "192.168.1.0/24"
	ti.Focus()
	ti.Width = 50

	vlsmTi := textinput.New()
	vlsmTi.Placeholder = "24 (for /24)"
	vlsmTi.Width = 30

	delegate := list.NewDefaultDelegate()
	l := list.New([]list.Item{}, delegate, 0, 0)
	l.Title = "Results"

	return model{
		input:       ti,
		vlsmInput:   vlsmTi,
		currentView: ViewMain,
		list:        l,
	}
}

// renderHelp returns a nicely formatted help screen.
func renderHelp() string {
	helpContent := lipgloss.JoinVertical(lipgloss.Left,
		titleStyle.Render("❔ Help — Keyboard Shortcuts"),
		"",
		"General:",
		"  enter          Calculate current CIDR input",
		"  esc            Clear input and return to main view",
		"  q              Quit the application",
		"  ?              Show this help screen",
		"",
		"Core Features:",
		"  s              Subnet splitting mode",
		"  v              VLSM (Variable Length Subnet Mask) mode",
		"  a              Allocate VLSM after entering prefixes",
		"  h              View calculation history",
		"  c              Copy current CIDR to clipboard",
		"  e              Export current subnets to CSV",
		"",
		"List Navigation (Subnet / History / VLSM):",
		"  ↑ / ↓          Move selection",
		"  enter          Select and load CIDR into main view",
		"",
		"Input Tips:",
		"  • 192.168.10.0/24",
		"  • 10.0.0.0/16",
		"  • In subnet split: type new prefix (e.g. 26) then press Enter",
		"",
		"Press any key to return to main view.",
	)

	return borderStyle.Width(70).Render(helpContent)
}

// renderInfo formats the main-screen bordered panel: addresses, hosts, mask, and tree view.
func renderInfo(info *CIDRInfo) string {
	return borderStyle.Render(lipgloss.JoinVertical(lipgloss.Left,
		validStyle.Render("✓ "+info.CIDR),
		fmt.Sprintf("Network     : %s", info.Network),
		fmt.Sprintf("Broadcast   : %s", info.Broadcast),
		fmt.Sprintf("Usable      : %s — %s", info.FirstUsable, info.LastUsable),
		fmt.Sprintf("Hosts       : %s", info.HostsDisplay()),
		fmt.Sprintf("Prefix      : /%d", info.Prefix),
		fmt.Sprintf("Mask        : %s", net.IP(info.Mask)),
		info.RenderTree(),
	))
}

// Init starts the blinking cursor on the active text input.
func (m model) Init() tea.Cmd {
	return textinput.Blink
}

// calculate parses the main input, stores mainInfo, and prepends to history.
func (m *model) calculate() {
	info, err := parseCIDR(m.input.Value())
	if err != nil {
		m.err = err
		return
	}
	m.mainInfo = info
	m.err = nil
	m.status = ""
	m.addToHistory(*info)
}

// addToHistory prepends an entry to the history ring, capping at maxHistory.
func (m *model) addToHistory(info CIDRInfo) {
	m.history = append([]CIDRInfo{info}, m.history...)
	if len(m.history) > maxHistory {
		m.history = m.history[:maxHistory]
	}
}

// switchView transitions to a new view, sets a status message, and rebuilds the list if needed.
func (m *model) switchView(v View, status string) {
	m.currentView = v
	m.status = status
	if v == ViewSubnetSplit || v == ViewVLSM || v == ViewHistory {
		m.updateList()
	}
}

// updateList rebuilds list items from subnets (split/VLSM) or history depending on currentView.
func (m *model) updateList() {
	var items []list.Item
	switch m.currentView {
	case ViewSubnetSplit, ViewVLSM:
		for _, s := range m.subnets {
			items = append(items, listItem{s})
		}
	case ViewHistory:
		for _, h := range m.history {
			items = append(items, listItem{h})
		}
	}
	m.list.SetItems(items)
}

// listItem adapts CIDRInfo for charmbracelet/bubbles list rendering and fuzzy filter.
type listItem struct{ CIDRInfo }

func (i listItem) Title() string       { return i.CIDR }
func (i listItem) Description() string { return fmt.Sprintf("/%d • %s hosts", i.Prefix, i.HostsDisplay()) }
func (i listItem) FilterValue() string { return i.CIDR }

// Update handles resize, keyboard shortcuts, and routes messages to input, VLSM input, or list.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.list.SetSize(msg.Width-6, msg.Height-15)

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit

		case "enter":
			switch m.currentView {
			case ViewMain:
				m.calculate()
			case ViewVLSM:
				if m.mainInfo == nil {
					m.err = fmt.Errorf("calculate a parent network first")
				} else if prefix, err := strconv.Atoi(m.vlsmInput.Value()); err != nil {
					m.err = fmt.Errorf("invalid prefix: %w", err)
				} else {
					m.vlsmAlloc = append(m.vlsmAlloc, CIDRInfo{Prefix: prefix})
					m.status = fmt.Sprintf("Added /%d request", prefix)
					m.err = nil
					m.vlsmInput.SetValue("")
				}
			}

		case "s":
			if m.mainInfo == nil {
				m.err = fmt.Errorf("calculate a network first")
			} else {
				m.switchView(ViewSubnetSplit, "Enter new prefix in input and press Enter")
			}

		case "v":
			m.currentView = ViewVLSM
			m.vlsmInput.Focus()
			m.status = "Enter prefix lengths one by one, then 'a' to allocate"

		case "a":
			if m.mainInfo == nil {
				m.err = fmt.Errorf("calculate a parent network first")
			} else if len(m.vlsmAlloc) == 0 {
				m.err = fmt.Errorf("queue at least one prefix before allocating")
			} else {
				prefixes := make([]int, len(m.vlsmAlloc))
				for i, v := range m.vlsmAlloc {
					prefixes[i] = v.Prefix
				}
				alloc, err := allocateVLSM(m.mainInfo, prefixes)
				if err != nil {
					m.err = err
				} else {
					m.subnets = alloc
					m.err = nil
					m.switchView(ViewVLSM, "VLSM allocation complete")
				}
			}

		case "h":
			m.switchView(ViewHistory, "")

		case "c":
			if m.mainInfo != nil {
				if err := clipboard.WriteAll(m.mainInfo.CIDR); err != nil {
					m.err = fmt.Errorf("clipboard: %w", err)
				} else {
					m.status = "Copied: " + m.mainInfo.CIDR
				}
			}

		case "e":
			if len(m.subnets) > 0 {
				filename := fmt.Sprintf("cidr_export_%s.csv", time.Now().Format("20060102_150405"))
				if err := exportToCSV(m.subnets, filename); err == nil {
					m.status = "Exported to " + filename
				} else {
					m.err = err
				}
			}

		case "?":
			m.currentView = ViewHelp
			return m, nil

		case "esc":
			m.input.SetValue("")
			m.vlsmInput.SetValue("")
			m.err = nil
			m.status = ""
			m.currentView = ViewMain
		}
	}

	switch m.currentView {
	case ViewVLSM:
		m.vlsmInput, cmd = m.vlsmInput.Update(msg)
	case ViewSubnetSplit, ViewHistory:
		m.list, cmd = m.list.Update(msg)
	default:
		m.input, cmd = m.input.Update(msg)
	}

	return m, cmd
}

// View renders the full terminal frame: title, input, errors/status, active panel, and help.
func (m model) View() string {
	var b strings.Builder

	b.WriteString(titleStyle.Render("🌐 CIDR TUI — Professional Network Engineer Tool") + "\n\n")
	b.WriteString(m.input.View() + "\n\n")

	if m.err != nil {
		b.WriteString(errorStyle.Render("✗ "+m.err.Error()) + "\n")
	}
	if m.status != "" {
		b.WriteString(validStyle.Render("✓ "+m.status) + "\n")
	}

	switch m.currentView {
	case ViewMain:
		if m.mainInfo != nil {
			b.WriteString(renderInfo(m.mainInfo))
		}
	case ViewSubnetSplit, ViewHistory, ViewVLSM:
		b.WriteString(borderStyle.Render(m.list.View()))
		if m.currentView == ViewVLSM {
			b.WriteString("\n\nVLSM Input: " + m.vlsmInput.View())
			b.WriteString("\n(a = allocate | esc = back)")
		}
	case ViewHelp:
		b.WriteString(renderHelp())
	}

	help := "enter: calc | s: split | v: vlsm | h: history | c: copy | e: export | ?: help | esc: back | q: quit"
	b.WriteString("\n\n" + helpStyle.Render(help))

	return lipgloss.NewStyle().Width(m.width).Align(lipgloss.Left).Render(b.String())
}

// main runs the Bubble Tea program in alternate-screen mode with mouse cell motion.
func main() {
	p := tea.NewProgram(initialModel(), tea.WithAltScreen(), tea.WithMouseCellMotion())

	if _, err := p.Run(); err != nil {
		fmt.Println("Error:", err)
		os.Exit(1)
	}
}
