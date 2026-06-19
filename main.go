// Package main implements cidr-tui, a terminal UI for network engineers.
// Features include CIDR parsing (IPv4/IPv6), host and usable-range calculation,
// calculation history, VLSM allocation, a text network tree view, and CSV export.
package main

import (
	"encoding/csv"
	"fmt"
	"math/big"
	"net"
	"os"
	"sort"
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

// View identifies the active screen in the TUI.
type View int

const (
	ViewMain        View = iota // Calculator: CIDR input and network breakdown
	ViewSubnetSplit             // List view for subnet split results (prefix entered on main input)
	ViewVLSM                    // Variable-length subnet planning: queue prefixes, then allocate
	ViewHistory                 // Browse recently calculated networks
	ViewHelp                    // Help screen
)

// CIDRInfo holds parsed details for one network block.
type CIDRInfo struct {
	CIDR        string   // User input or derived CIDR string
	Network     net.IP   // Network address (host bits cleared)
	Broadcast   net.IP   // Last address in the range (IPv4 broadcast; IPv6 range end)
	FirstUsable net.IP   // First assignable host where applicable
	LastUsable  net.IP   // Last assignable host where applicable
	TotalHosts  *big.Int // 2^(address bits − prefix)
	UsableHosts *big.Int // Total minus reserved network/broadcast on typical IPv4 subnets
	Prefix      int      // CIDR prefix length (e.g. 24)
	Mask        net.IPMask
	IsIPv6      bool
}

// model is the Bubble Tea application state.
type model struct {
	input       textinput.Model // Primary CIDR/IP input on the main screen
	mainInfo    *CIDRInfo       // Latest successful calculation
	subnets     []CIDRInfo      // Output of VLSM allocation (also used for split list display)
	vlsmAlloc   []CIDRInfo      // Queued prefix lengths before VLSM allocation (Prefix field only)
	history     []CIDRInfo      // Newest-first history ring (max 30 entries)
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

// parseCIDR parses "addr/prefix" or a bare IP (treated as /32 for IPv4).
// Host counts use big.Int so IPv6 ranges do not overflow fixed-width integers.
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
			return nil, fmt.Errorf("invalid IP address")
		}
		_, ipnet, err = net.ParseCIDR(input + "/32")
	}
	if err != nil {
		return nil, fmt.Errorf("invalid CIDR: %w", err)
	}

	prefix, bits := ipnet.Mask.Size()
	if bits == 0 {
		return nil, fmt.Errorf("non-contiguous subnet mask")
	}
	isIPv6 := ip.To4() == nil

	total := new(big.Int)
	if isIPv6 {
		// Set bit (128−prefix) to get 2^(128−prefix) without int64 overflow.
		total.SetBit(total, 128-prefix, 1)
	} else {
		total.SetUint64(1 << uint(32-prefix))
	}

	usable := new(big.Int).Set(total)
	if !isIPv6 && prefix <= 30 {
		usable.Sub(usable, big.NewInt(2)) // reserve network + broadcast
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

// allocateVLSM lays out non-overlapping child subnets inside parent, one per requested prefix.
// Prefixes are sorted ascending so larger subnets (smaller prefix numbers) are allocated first.
// IPv4 stepping uses the subnet size; IPv6 uses a simplified increment (see incrementIP).
func allocateVLSM(parent *CIDRInfo, prefixes []int) ([]CIDRInfo, error) {
	if parent == nil {
		return nil, fmt.Errorf("no parent network")
	}
	if len(prefixes) == 0 {
		return nil, fmt.Errorf("no subnets requested")
	}

	sort.Ints(prefixes)

	_, ipnet, err := net.ParseCIDR(parent.CIDR)
	if err != nil {
		return nil, fmt.Errorf("invalid parent CIDR %q: %w", parent.CIDR, err)
	}
	currentIP := make(net.IP, len(ipnet.IP))
	copy(currentIP, ipnet.IP)

	var allocated []CIDRInfo

	maxPrefix := 32
	if parent.IsIPv6 {
		maxPrefix = 128
	}

	for _, p := range prefixes {
		if p < parent.Prefix {
			return nil, fmt.Errorf("subnet /%d is larger than parent", p)
		}
		if p < 0 || p > maxPrefix {
			return nil, fmt.Errorf("prefix /%d out of valid range 0–%d", p, maxPrefix)
		}

		cidrStr := fmt.Sprintf("%s/%d", currentIP, p)
		info, err := parseCIDR(cidrStr)
		if err != nil {
			return nil, err
		}
		allocated = append(allocated, *info)

		step := uint(1) << uint(32-p)
		if parent.IsIPv6 {
			step = 1 << 16 // conservative placeholder; full IPv6 stride not implemented
		}
		incrementIP(currentIP, step)
	}

	return allocated, nil
}

// incrementIP adds step to ip in place, propagating carry from the least significant byte.
func incrementIP(ip net.IP, step uint) {
	for i := len(ip) - 1; i >= 0; i-- {
		carry := uint(ip[i]) + step
		ip[i] = byte(carry)
		step = carry >> 8
		if step == 0 {
			break
		}
	}
}

// renderBinaryTree returns a simple text hierarchy for the network (not a full binary trie).
func renderBinaryTree(info *CIDRInfo) string {
	if info == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("Binary Tree View (simplified):\n")
	b.WriteString(fmt.Sprintf("Root: %s/%d\n", info.Network, info.Prefix))
	b.WriteString("├── Network:  " + info.Network.String() + "\n")
	b.WriteString("├── Broadcast:" + info.Broadcast.String() + "\n")
	b.WriteString("└── Usable:   " + info.FirstUsable.String() + " — " + info.LastUsable.String() + "\n")
	return b.String()
}

// renderHelp returns a nicely formatted help screen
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

// exportToCSV writes a header row and one row per CIDRInfo to filename.
// O_EXCL prevents following symlinks or overwriting existing files (CWE-59).
// Mode 0600 restricts read/write to the owner (CWE-732).
func exportToCSV(items []CIDRInfo, filename string) (retErr error) {
	f, err := os.OpenFile(filename, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); retErr == nil {
			retErr = closeErr
		}
	}()

	w := csv.NewWriter(f)

	if err := w.Write([]string{"CIDR", "Network", "Broadcast", "First Usable", "Last Usable", "Usable Hosts", "Prefix"}); err != nil {
		return err
	}

	for _, item := range items {
		if err := w.Write([]string{
			item.CIDR,
			item.Network.String(),
			item.Broadcast.String(),
			item.FirstUsable.String(),
			item.LastUsable.String(),
			item.UsableHosts.String(),
			strconv.Itoa(item.Prefix),
		}); err != nil {
			return err
		}
	}

	w.Flush()
	return w.Error()
}

// renderInfo formats the main-screen bordered panel: addresses, hosts, mask, and tree view.
func renderInfo(info *CIDRInfo) string {
	hostsStr := info.UsableHosts.String()
	if info.IsIPv6 {
		hostsStr += " (very large)"
	}
	return borderStyle.Render(lipgloss.JoinVertical(lipgloss.Left,
		validStyle.Render("✓ "+info.CIDR),
		fmt.Sprintf("Network     : %s", info.Network),
		fmt.Sprintf("Broadcast   : %s", info.Broadcast),
		fmt.Sprintf("Usable      : %s — %s", info.FirstUsable, info.LastUsable),
		fmt.Sprintf("Hosts       : %s", hostsStr),
		fmt.Sprintf("Prefix      : /%d", info.Prefix),
		fmt.Sprintf("Mask        : %s", net.IP(info.Mask)),
		renderBinaryTree(info),
	))
}

// Init starts the blinking cursor on the active text input.
func (m model) Init() tea.Cmd {
	return textinput.Blink
}

// calculate parses the main input, stores mainInfo, and prepends to history (max 30).
func (m *model) calculate() {
	info, err := parseCIDR(m.input.Value())
	if err != nil {
		m.err = err
		return
	}
	m.mainInfo = info
	m.err = nil
	m.status = ""

	m.history = append([]CIDRInfo{*info}, m.history...)
	if len(m.history) > 30 {
		m.history = m.history[:30]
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
func (i listItem) Description() string { return fmt.Sprintf("/%d • %s hosts", i.Prefix, i.UsableHosts) }
func (i listItem) FilterValue() string { return i.CIDR }

// Update handles resize, keyboard shortcuts, and routes messages to input, VLSM input, or list.
//
// Keybindings:
//   - enter: calculate (main) or queue VLSM prefix (vlsm view)
//   - s: open subnet split view
//   - v / a: VLSM mode / run allocation from queued prefixes
//   - h: history list
//   - c: copy current CIDR to clipboard
//   - e: export subnets to timestamped CSV
//   - esc: reset inputs and return to main view
//   - q / ctrl+c: quit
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
					maxPrefix := 32
					if m.mainInfo.IsIPv6 {
						maxPrefix = 128
					}
					if prefix < 0 || prefix > maxPrefix {
						m.err = fmt.Errorf("prefix must be 0–%d", maxPrefix)
					} else {
						m.vlsmAlloc = append(m.vlsmAlloc, CIDRInfo{Prefix: prefix})
						m.status = fmt.Sprintf("Added /%d request", prefix)
						m.err = nil
						m.vlsmInput.SetValue("")
					}
				}
			}

		case "s":
			if m.mainInfo == nil {
				m.err = fmt.Errorf("calculate a network first")
			} else {
				m.currentView = ViewSubnetSplit
				m.status = "Enter new prefix in input and press Enter"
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
					m.currentView = ViewVLSM
					m.status = "VLSM allocation complete"
					m.err = nil
					m.updateList()
				}
			}

		case "h":
			m.currentView = ViewHistory
			m.updateList()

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
