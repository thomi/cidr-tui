// Package main implements cidr-tui, a terminal UI for network engineers to
// parse CIDR notation, inspect network boundaries and host counts, split
// subnets, browse calculation history, and copy results to the clipboard.
package main

import (
	"fmt"
	"math/big"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Lipgloss styles for titles, validation feedback, errors, help text, and bordered panels.
var (
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("63")).Padding(0, 1)
	validStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	errorStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	helpStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Italic(true)
	borderStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("238")).Padding(1, 2)
	_           = lipgloss.NewStyle().Foreground(lipgloss.Color("212")).Bold(true)
)

// View identifies which screen the TUI is currently showing.
type View int

const (
	ViewMain        View = iota // Primary calculator: input + CIDR breakdown
	ViewSubnetSplit             // List of child subnets after a split operation
	ViewVLSM                    // Placeholder for variable-length subnet planning
	ViewHistory                 // List of recently calculated networks
)

// CIDRInfo holds parsed network details for a single CIDR block.
type CIDRInfo struct {
	CIDR        string   // Original or normalized user input (e.g. "192.168.1.0/24")
	Network     net.IP   // Network address (host bits cleared)
	Broadcast   net.IP   // Last address in the subnet (IPv4; same role for IPv6 range end)
	FirstUsable net.IP   // First assignable host (IPv4 excludes network address when applicable)
	LastUsable  net.IP   // Last assignable host (IPv4 excludes broadcast when applicable)
	TotalHosts  *big.Int // 2^(address bits − prefix); may exceed uint64 for IPv6
	UsableHosts *big.Int // Total minus reserved network/broadcast on typical IPv4 subnets
	Prefix      int      // CIDR prefix length (e.g. 24)
	Mask        net.IPMask
	IsIPv6      bool
}

// model is the Bubble Tea application state.
type model struct {
	input       textinput.Model // CIDR or IP input on main and split flows
	mainInfo    *CIDRInfo       // Result of the latest successful calculation
	subnets     []CIDRInfo      // Children produced by subnet splitting
	vlsmAlloc   []CIDRInfo      // Reserved for future VLSM planner output
	history     []CIDRInfo      // Newest-first ring of past calculations (max 20)
	currentView View
	list        list.Model // Selectable list for subnet split and history views
	width       int
	height      int
	err         error  // Last parse or operation error shown below the input
	status      string // Transient success hint (copy, load from list, etc.)
}

// initialModel constructs the default TUI state with a focused text input and empty list.
func initialModel() model {
	ti := textinput.New()
	ti.Placeholder = "192.168.1.0/24"
	ti.Focus()
	ti.Width = 50

	delegate := list.NewDefaultDelegate()
	l := list.New([]list.Item{}, delegate, 0, 0)
	l.Title = "Subnets / History"

	return model{
		input:       ti,
		currentView: ViewMain,
		list:        l,
	}
}

// Init starts the text input cursor blink animation.
func (m model) Init() tea.Cmd {
	return textinput.Blink
}

// parseCIDR accepts a CIDR string ("10.0.0.0/8") or bare IP (treated as /32 for IPv4).
// It returns network boundaries, mask, and host counts using big.Int for large IPv6 ranges.
func parseCIDR(input string) (*CIDRInfo, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, fmt.Errorf("empty input")
	}

	var ipnet *net.IPNet
	var ip net.IP
	var err error

	if strings.Contains(input, "/") {
		ip, ipnet, err = net.ParseCIDR(input)
	} else {
		ip = net.ParseIP(input)
		if ip == nil {
			return nil, fmt.Errorf("invalid IP")
		}
		// Bare IPv4 address: assume a single-host /32 network.
		_, ipnet, err = net.ParseCIDR(input + "/32")
	}
	if err != nil {
		return nil, err
	}

	prefix, _ := ipnet.Mask.Size()
	isIPv6 := ip.To4() == nil

	total := new(big.Int)
	if isIPv6 {
		// 2^(128 − prefix); Lsh avoids int64 overflow for large exponents.
		total.Lsh(big.NewInt(1), uint(128-prefix))
	} else {
		total.SetUint64(1 << uint(32-prefix))
	}

	usable := new(big.Int).Set(total)
	// Classic IPv4 LANs reserve network and broadcast addresses on prefixes /30 and wider.
	if !isIPv6 && prefix <= 30 {
		usable.Sub(usable, big.NewInt(2))
	}

	broadcast := make(net.IP, len(ipnet.IP))
	copy(broadcast, ipnet.IP)
	for i := range broadcast {
		broadcast[i] |= ^ipnet.Mask[i]
	}

	first := make(net.IP, len(ipnet.IP))
	copy(first, ipnet.IP)
	if !isIPv6 && prefix <= 30 {
		first[len(first)-1]++
	}

	last := make(net.IP, len(broadcast))
	copy(last, broadcast)
	if !isIPv6 && prefix <= 30 {
		last[len(last)-1]--
	}

	return &CIDRInfo{
		CIDR:        input,
		Network:     ipnet.IP,
		Broadcast:   broadcast,
		FirstUsable: first,
		LastUsable:  last,
		TotalHosts:  total,
		UsableHosts: usable,
		Prefix:      prefix,
		Mask:        ipnet.Mask,
		IsIPv6:      isIPv6,
	}, nil
}

// splitIntoSubnets divides parent into equal child subnets with the given newPrefix.
// Implementation is IPv4-oriented (32-bit step sizing); newPrefix must be greater than parent.Prefix.
func splitIntoSubnets(parent *CIDRInfo, newPrefix int) ([]CIDRInfo, error) {
	if newPrefix <= parent.Prefix {
		return nil, fmt.Errorf("new prefix must be larger")
	}

	_, ipnet, _ := net.ParseCIDR(parent.CIDR)
	step := 1 << uint(32-newPrefix)

	var subnets []CIDRInfo
	currentIP := make(net.IP, len(ipnet.IP))
	copy(currentIP, ipnet.IP)

	count := 1 << uint(newPrefix-parent.Prefix)
	for i := 0; i < count; i++ {
		cidrStr := fmt.Sprintf("%s/%d", currentIP, newPrefix)
		info, _ := parseCIDR(cidrStr)
		subnets = append(subnets, *info)

		// Advance to the next subnet base address by step (with carry).
		for j := len(currentIP) - 1; j >= 0; j-- {
			currentIP[j] += byte(step)
			if currentIP[j] != 0 {
				break
			}
		}
	}
	return subnets, nil
}

// calculate parses the current input, stores the result in mainInfo, and prepends to history.
func (m *model) calculate() {
	info, err := parseCIDR(m.input.Value())
	if err != nil {
		m.err = err
		return
	}
	m.mainInfo = info
	m.err = nil

	m.history = append([]CIDRInfo{*info}, m.history...)
	if len(m.history) > 20 {
		m.history = m.history[:20]
	}
}

// splitSubnets runs subnet division using newPrefixStr and switches to ViewSubnetSplit.
func (m *model) splitSubnets(newPrefixStr string) {
	if m.mainInfo == nil {
		m.err = fmt.Errorf("calculate a parent network first")
		return
	}
	newPrefix, err := strconv.Atoi(newPrefixStr)
	if err != nil {
		m.err = fmt.Errorf("invalid prefix")
		return
	}

	subs, err := splitIntoSubnets(m.mainInfo, newPrefix)
	if err != nil {
		m.err = err
		return
	}
	m.subnets = subs
	m.currentView = ViewSubnetSplit
	m.updateList()
}

// updateList refreshes the bubbles list from subnets or history depending on currentView.
func (m *model) updateList() {
	var items []list.Item
	switch m.currentView {
	case ViewSubnetSplit:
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

// listItem adapts CIDRInfo for charmbracelet/bubbles list rendering.
type listItem struct{ CIDRInfo }

func (i listItem) Title() string       { return i.CIDR }
func (i listItem) Description() string { return fmt.Sprintf("Hosts: %s", i.UsableHosts) }
func (i listItem) FilterValue() string { return i.CIDR }

// View renders the full terminal frame for the active screen and help line.
func (m model) View() string {
	var b strings.Builder

	b.WriteString(titleStyle.Render("🌐 CIDR TUI — Network Engineer Toolbox") + "\n\n")
	b.WriteString(m.input.View() + "\n")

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
	case ViewSubnetSplit:
		b.WriteString(borderStyle.Render(m.list.View()))
	case ViewHistory:
		b.WriteString(borderStyle.Render(m.list.View()))
	case ViewVLSM:
		b.WriteString("VLSM Planner (basic) — Coming in next iteration\n")
	}

	help := "enter: calc | s: split | v: vlsm | h: history | c: copy | esc: clear | q: quit"
	b.WriteString("\n" + helpStyle.Render(help))

	return lipgloss.NewStyle().Width(m.width).Align(lipgloss.Left).Render(b.String())
}

// renderInfo formats a bordered panel of network details for ViewMain.
func renderInfo(info *CIDRInfo) string {
	hostsStr := info.UsableHosts.String()
	if info.IsIPv6 {
		hostsStr += " (huge)"
	}
	return borderStyle.Render(lipgloss.JoinVertical(lipgloss.Left,
		validStyle.Render("✓ "+info.CIDR),
		fmt.Sprintf("Network      : %s", info.Network),
		fmt.Sprintf("Broadcast    : %s", info.Broadcast),
		fmt.Sprintf("Usable       : %s — %s", info.FirstUsable, info.LastUsable),
		fmt.Sprintf("Hosts        : %s", hostsStr),
		fmt.Sprintf("Prefix       : /%d", info.Prefix),
		fmt.Sprintf("Mask         : %s", net.IP(info.Mask)),
	))
}

// Update handles window resize, keyboard shortcuts, and delegates to input or list.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.list.SetSize(msg.Width-4, msg.Height-12)

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit

		case "enter":
			switch m.currentView {
			case ViewMain:
				m.calculate()
			case ViewSubnetSplit, ViewHistory:
				if selected, ok := m.list.SelectedItem().(listItem); ok {
					m.mainInfo = &selected.CIDRInfo
					m.currentView = ViewMain
					m.status = "Loaded from list"
				}
			}

		case "s":
			// Suggest a child prefix two bits longer; user edits and presses enter to split.
			if m.mainInfo != nil {
				m.input.SetValue(strconv.Itoa(m.mainInfo.Prefix + 2))
				m.currentView = ViewMain
				m.status = "Enter new prefix then press ENTER"
			}

		case "v":
			m.currentView = ViewVLSM
			m.status = "VLSM mode (basic version)"

		case "h":
			m.currentView = ViewHistory
			m.updateList()

		case "c":
			if m.mainInfo != nil {
				_ = clipboard.WriteAll(m.mainInfo.CIDR)
				m.status = "Copied to clipboard: " + m.mainInfo.CIDR
			}

		case "esc":
			m.input.SetValue("")
			m.err = nil
			m.status = ""
			if m.currentView != ViewMain {
				m.currentView = ViewMain
			}
		}

		// Quick split: typing "/26" on the main view immediately subdivides the current network.
		if strings.HasPrefix(m.input.Value(), "/") && m.currentView == ViewMain {
			if num, err := strconv.Atoi(strings.TrimPrefix(m.input.Value(), "/")); err == nil {
				m.splitSubnets(strconv.Itoa(num))
				m.input.SetValue("")
			}
		}
	}

	if m.currentView == ViewSubnetSplit || m.currentView == ViewHistory {
		m.list, cmd = m.list.Update(msg)
	} else {
		m.input, cmd = m.input.Update(msg)
	}

	return m, cmd
}

// main runs the Bubble Tea program in alternate-screen mode with mouse cell motion.
func main() {
	p := tea.NewProgram(initialModel(), tea.WithAltScreen(), tea.WithMouseCellMotion())

	if _, err := p.Run(); err != nil {
		fmt.Println("Error running program:", err)
		os.Exit(1)
	}
}
