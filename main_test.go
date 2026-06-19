package main

import (
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// ---------------------------------------------------------------------------
// parseCIDR
// ---------------------------------------------------------------------------

func TestParseCIDR_IPv4Standard(t *testing.T) {
	info, err := parseCIDR("192.168.1.0/24")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.Prefix != 24 {
		t.Errorf("prefix = %d, want 24", info.Prefix)
	}
	if info.Network.String() != "192.168.1.0" {
		t.Errorf("network = %s, want 192.168.1.0", info.Network)
	}
	if info.Broadcast.String() != "192.168.1.255" {
		t.Errorf("broadcast = %s, want 192.168.1.255", info.Broadcast)
	}
	if info.FirstUsable.String() != "192.168.1.1" {
		t.Errorf("firstUsable = %s, want 192.168.1.1", info.FirstUsable)
	}
	if info.LastUsable.String() != "192.168.1.254" {
		t.Errorf("lastUsable = %s, want 192.168.1.254", info.LastUsable)
	}
	if info.TotalHosts.Cmp(big.NewInt(256)) != 0 {
		t.Errorf("totalHosts = %s, want 256", info.TotalHosts)
	}
	if info.UsableHosts.Cmp(big.NewInt(254)) != 0 {
		t.Errorf("usableHosts = %s, want 254", info.UsableHosts)
	}
	if info.IsIPv6 {
		t.Error("expected IPv4, got IPv6")
	}
}

func TestParseCIDR_IPv4Slash16(t *testing.T) {
	info, err := parseCIDR("10.0.0.0/16")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.Prefix != 16 {
		t.Errorf("prefix = %d, want 16", info.Prefix)
	}
	if info.Network.String() != "10.0.0.0" {
		t.Errorf("network = %s, want 10.0.0.0", info.Network)
	}
	if info.Broadcast.String() != "10.0.255.255" {
		t.Errorf("broadcast = %s, want 10.0.255.255", info.Broadcast)
	}
	if info.TotalHosts.Cmp(big.NewInt(65536)) != 0 {
		t.Errorf("totalHosts = %s, want 65536", info.TotalHosts)
	}
	if info.UsableHosts.Cmp(big.NewInt(65534)) != 0 {
		t.Errorf("usableHosts = %s, want 65534", info.UsableHosts)
	}
}

func TestParseCIDR_IPv4Slash32(t *testing.T) {
	info, err := parseCIDR("10.1.2.3/32")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.Prefix != 32 {
		t.Errorf("prefix = %d, want 32", info.Prefix)
	}
	if info.TotalHosts.Cmp(big.NewInt(1)) != 0 {
		t.Errorf("totalHosts = %s, want 1", info.TotalHosts)
	}
	// /32 has prefix > 30, so usable == total (no network/broadcast subtraction)
	if info.UsableHosts.Cmp(big.NewInt(1)) != 0 {
		t.Errorf("usableHosts = %s, want 1", info.UsableHosts)
	}
}

func TestParseCIDR_IPv4Slash31(t *testing.T) {
	info, err := parseCIDR("10.0.0.0/31")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.Prefix != 31 {
		t.Errorf("prefix = %d, want 31", info.Prefix)
	}
	if info.TotalHosts.Cmp(big.NewInt(2)) != 0 {
		t.Errorf("totalHosts = %s, want 2", info.TotalHosts)
	}
	// /31 point-to-point: no network/broadcast subtraction
	if info.UsableHosts.Cmp(big.NewInt(2)) != 0 {
		t.Errorf("usableHosts = %s, want 2", info.UsableHosts)
	}
}

func TestParseCIDR_IPv4Slash30(t *testing.T) {
	info, err := parseCIDR("10.0.0.0/30")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.TotalHosts.Cmp(big.NewInt(4)) != 0 {
		t.Errorf("totalHosts = %s, want 4", info.TotalHosts)
	}
	if info.UsableHosts.Cmp(big.NewInt(2)) != 0 {
		t.Errorf("usableHosts = %s, want 2", info.UsableHosts)
	}
	if info.FirstUsable.String() != "10.0.0.1" {
		t.Errorf("firstUsable = %s, want 10.0.0.1", info.FirstUsable)
	}
	if info.LastUsable.String() != "10.0.0.2" {
		t.Errorf("lastUsable = %s, want 10.0.0.2", info.LastUsable)
	}
}

func TestParseCIDR_BareIPv4(t *testing.T) {
	info, err := parseCIDR("10.1.2.3")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.Prefix != 32 {
		t.Errorf("prefix = %d, want 32 for bare IP", info.Prefix)
	}
	if info.TotalHosts.Cmp(big.NewInt(1)) != 0 {
		t.Errorf("totalHosts = %s, want 1", info.TotalHosts)
	}
}

func TestParseCIDR_IPv6(t *testing.T) {
	info, err := parseCIDR("2001:db8::/32")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !info.IsIPv6 {
		t.Error("expected IPv6")
	}
	if info.Prefix != 32 {
		t.Errorf("prefix = %d, want 32", info.Prefix)
	}
	// 2^(128-32) = 2^96
	expected := new(big.Int).Exp(big.NewInt(2), big.NewInt(96), nil)
	if info.TotalHosts.Cmp(expected) != 0 {
		t.Errorf("totalHosts = %s, want %s", info.TotalHosts, expected)
	}
	// IPv6 does not subtract network/broadcast
	if info.UsableHosts.Cmp(expected) != 0 {
		t.Errorf("usableHosts = %s, want %s", info.UsableHosts, expected)
	}
}

func TestParseCIDR_IPv6Slash128(t *testing.T) {
	info, err := parseCIDR("::1/128")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !info.IsIPv6 {
		t.Error("expected IPv6")
	}
	if info.TotalHosts.Cmp(big.NewInt(1)) != 0 {
		t.Errorf("totalHosts = %s, want 1", info.TotalHosts)
	}
}

func TestParseCIDR_WhitespaceHandling(t *testing.T) {
	info, err := parseCIDR("  192.168.1.0/24  ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.Prefix != 24 {
		t.Errorf("prefix = %d, want 24", info.Prefix)
	}
}

func TestParseCIDR_EmptyInput(t *testing.T) {
	_, err := parseCIDR("")
	if err == nil {
		t.Fatal("expected error for empty input")
	}
	if !strings.Contains(err.Error(), "empty input") {
		t.Errorf("error = %q, want 'empty input'", err)
	}
}

func TestParseCIDR_InvalidIP(t *testing.T) {
	_, err := parseCIDR("not-an-ip")
	if err == nil {
		t.Fatal("expected error for invalid IP")
	}
}

func TestParseCIDR_InvalidCIDR(t *testing.T) {
	_, err := parseCIDR("192.168.1.0/99")
	if err == nil {
		t.Fatal("expected error for invalid CIDR")
	}
}

func TestParseCIDR_Slash8(t *testing.T) {
	info, err := parseCIDR("10.0.0.0/8")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.Prefix != 8 {
		t.Errorf("prefix = %d, want 8", info.Prefix)
	}
	if info.TotalHosts.Cmp(big.NewInt(1<<24)) != 0 {
		t.Errorf("totalHosts = %s, want %d", info.TotalHosts, 1<<24)
	}
	if info.UsableHosts.Cmp(big.NewInt(1<<24-2)) != 0 {
		t.Errorf("usableHosts = %s, want %d", info.UsableHosts, 1<<24-2)
	}
}

func TestParseCIDR_MaskBytes(t *testing.T) {
	info, err := parseCIDR("172.16.0.0/12")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := net.CIDRMask(12, 32)
	if !net.IP(info.Mask).Equal(net.IP(want)) {
		t.Errorf("mask = %v, want %v", info.Mask, want)
	}
}

// ---------------------------------------------------------------------------
// incrementIP
// ---------------------------------------------------------------------------

func TestIncrementIP_SingleStep(t *testing.T) {
	ip := net.ParseIP("192.168.1.0").To4()
	incrementIP(ip, 1)
	if ip.String() != "192.168.1.1" {
		t.Errorf("got %s, want 192.168.1.1", ip)
	}
}

func TestIncrementIP_CrossByte(t *testing.T) {
	ip := net.ParseIP("192.168.0.255").To4()
	incrementIP(ip, 1)
	if ip.String() != "192.168.1.0" {
		t.Errorf("got %s, want 192.168.1.0", ip)
	}
}

func TestIncrementIP_LargeStep(t *testing.T) {
	ip := net.ParseIP("10.0.0.0").To4()
	incrementIP(ip, 256) // step by one /24
	if ip.String() != "10.0.1.0" {
		t.Errorf("got %s, want 10.0.1.0", ip)
	}
}

func TestIncrementIP_Wrap(t *testing.T) {
	ip := net.ParseIP("10.0.255.0").To4()
	incrementIP(ip, 512) // step by two /24s
	if ip.String() != "10.1.1.0" {
		t.Errorf("got %s, want 10.1.1.0", ip)
	}
}

func TestIncrementIP_ZeroStep(t *testing.T) {
	ip := net.ParseIP("1.2.3.4").To4()
	incrementIP(ip, 0)
	if ip.String() != "1.2.3.4" {
		t.Errorf("got %s, want 1.2.3.4 (unchanged)", ip)
	}
}

func TestIncrementIP_MultiByteCarry(t *testing.T) {
	ip := net.ParseIP("10.255.255.0").To4()
	incrementIP(ip, 256)
	if ip.String() != "11.0.0.0" {
		t.Errorf("got %s, want 11.0.0.0", ip)
	}
}

// ---------------------------------------------------------------------------
// allocateVLSM
// ---------------------------------------------------------------------------

func TestAllocateVLSM_Basic(t *testing.T) {
	parent, err := parseCIDR("192.168.0.0/24")
	if err != nil {
		t.Fatalf("parse parent: %v", err)
	}
	alloc, err := allocateVLSM(parent, []int{26, 26, 26, 26})
	if err != nil {
		t.Fatalf("allocateVLSM: %v", err)
	}
	if len(alloc) != 4 {
		t.Fatalf("len = %d, want 4", len(alloc))
	}
	want := []string{
		"192.168.0.0",
		"192.168.0.64",
		"192.168.0.128",
		"192.168.0.192",
	}
	for i, a := range alloc {
		if a.Network.String() != want[i] {
			t.Errorf("alloc[%d].Network = %s, want %s", i, a.Network, want[i])
		}
		if a.Prefix != 26 {
			t.Errorf("alloc[%d].Prefix = %d, want 26", i, a.Prefix)
		}
	}
}

func TestAllocateVLSM_MixedPrefixes(t *testing.T) {
	parent, err := parseCIDR("10.0.0.0/16")
	if err != nil {
		t.Fatalf("parse parent: %v", err)
	}
	// Request /24 and /25 — sorted ascending, so /24 first then /25.
	alloc, err := allocateVLSM(parent, []int{25, 24})
	if err != nil {
		t.Fatalf("allocateVLSM: %v", err)
	}
	if len(alloc) != 2 {
		t.Fatalf("len = %d, want 2", len(alloc))
	}
	// /24 is allocated first (sorted ascending)
	if alloc[0].Prefix != 24 {
		t.Errorf("alloc[0].Prefix = %d, want 24", alloc[0].Prefix)
	}
	if alloc[1].Prefix != 25 {
		t.Errorf("alloc[1].Prefix = %d, want 25", alloc[1].Prefix)
	}
}

func TestAllocateVLSM_NilParent(t *testing.T) {
	_, err := allocateVLSM(nil, []int{24})
	if err == nil {
		t.Fatal("expected error for nil parent")
	}
}

func TestAllocateVLSM_NoPrefixes(t *testing.T) {
	parent, err := parseCIDR("10.0.0.0/24")
	if err != nil {
		t.Fatalf("parse parent: %v", err)
	}
	_, err = allocateVLSM(parent, []int{})
	if err == nil {
		t.Fatal("expected error for empty prefixes")
	}
}

func TestAllocateVLSM_PrefixTooLarge(t *testing.T) {
	parent, err := parseCIDR("10.0.0.0/24")
	if err != nil {
		t.Fatalf("parse parent: %v", err)
	}
	_, err = allocateVLSM(parent, []int{16})
	if err == nil {
		t.Fatal("expected error for prefix smaller than parent")
	}
	if !strings.Contains(err.Error(), "larger than parent") {
		t.Errorf("error = %q, expected 'larger than parent'", err)
	}
}

func TestAllocateVLSM_SingleSubnet(t *testing.T) {
	parent, err := parseCIDR("172.16.0.0/24")
	if err != nil {
		t.Fatalf("parse parent: %v", err)
	}
	alloc, err := allocateVLSM(parent, []int{25})
	if err != nil {
		t.Fatalf("allocateVLSM: %v", err)
	}
	if len(alloc) != 1 {
		t.Fatalf("len = %d, want 1", len(alloc))
	}
	if alloc[0].Network.String() != "172.16.0.0" {
		t.Errorf("network = %s, want 172.16.0.0", alloc[0].Network)
	}
	if alloc[0].Prefix != 25 {
		t.Errorf("prefix = %d, want 25", alloc[0].Prefix)
	}
}

// ---------------------------------------------------------------------------
// renderBinaryTree
// ---------------------------------------------------------------------------

func TestRenderBinaryTree_NonNil(t *testing.T) {
	info, err := parseCIDR("10.0.0.0/24")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	result := renderBinaryTree(info)
	if !strings.Contains(result, "Root: 10.0.0.0/24") {
		t.Errorf("missing root line in:\n%s", result)
	}
	if !strings.Contains(result, "Network:") {
		t.Error("missing Network line")
	}
	if !strings.Contains(result, "Broadcast:") {
		t.Error("missing Broadcast line")
	}
	if !strings.Contains(result, "Usable:") {
		t.Error("missing Usable line")
	}
}

func TestRenderBinaryTree_Nil(t *testing.T) {
	result := renderBinaryTree(nil)
	if result != "" {
		t.Errorf("expected empty string for nil info, got %q", result)
	}
}

func TestRenderBinaryTree_ContainsTreeChars(t *testing.T) {
	info, err := parseCIDR("192.168.0.0/16")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	result := renderBinaryTree(info)
	if !strings.Contains(result, "├──") {
		t.Error("missing tree branch characters")
	}
	if !strings.Contains(result, "└──") {
		t.Error("missing tree leaf character")
	}
}

// ---------------------------------------------------------------------------
// renderHelp
// ---------------------------------------------------------------------------

func TestRenderHelp_ContainsKeyBindings(t *testing.T) {
	help := renderHelp()
	for _, keyword := range []string{"enter", "esc", "Quit", "VLSM", "history", "clipboard", "CSV"} {
		if !strings.Contains(strings.ToLower(help), strings.ToLower(keyword)) {
			t.Errorf("help text missing keyword %q", keyword)
		}
	}
}

func TestRenderHelp_NonEmpty(t *testing.T) {
	if len(renderHelp()) == 0 {
		t.Error("renderHelp returned empty string")
	}
}

// ---------------------------------------------------------------------------
// exportToCSV
// ---------------------------------------------------------------------------

func TestExportToCSV_Basic(t *testing.T) {
	items := make([]CIDRInfo, 0, 2)
	for _, cidr := range []string{"10.0.0.0/24", "10.0.1.0/24"} {
		info, err := parseCIDR(cidr)
		if err != nil {
			t.Fatalf("parse %s: %v", cidr, err)
		}
		items = append(items, *info)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "test_export.csv")
	if err := exportToCSV(items, path); err != nil {
		t.Fatalf("exportToCSV: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	content := string(data)
	// header
	if !strings.Contains(content, "CIDR,Network,Broadcast,First Usable,Last Usable,Usable Hosts,Prefix") {
		t.Error("missing CSV header")
	}
	// data rows
	if !strings.Contains(content, "10.0.0.0/24") {
		t.Error("missing first CIDR row")
	}
	if !strings.Contains(content, "10.0.1.0/24") {
		t.Error("missing second CIDR row")
	}
	// Should have 3 lines (header + 2 data)
	lines := strings.Split(strings.TrimSpace(content), "\n")
	if len(lines) != 3 {
		t.Errorf("line count = %d, want 3", len(lines))
	}
}

func TestExportToCSV_EmptyItems(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.csv")
	if err := exportToCSV([]CIDRInfo{}, path); err != nil {
		t.Fatalf("exportToCSV: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Errorf("expected only header line, got %d lines", len(lines))
	}
}

func TestExportToCSV_InvalidPath(t *testing.T) {
	info, _ := parseCIDR("10.0.0.0/24")
	err := exportToCSV([]CIDRInfo{*info}, "/nonexistent/dir/file.csv")
	if err == nil {
		t.Fatal("expected error for invalid path")
	}
}

func TestExportToCSV_ColumnValues(t *testing.T) {
	info, err := parseCIDR("192.168.1.0/24")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "cols.csv")
	if err := exportToCSV([]CIDRInfo{*info}, path); err != nil {
		t.Fatalf("export: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(lines))
	}
	fields := strings.Split(lines[1], ",")
	if len(fields) != 7 {
		t.Fatalf("expected 7 columns, got %d", len(fields))
	}
	if fields[1] != "192.168.1.0" {
		t.Errorf("Network column = %q, want 192.168.1.0", fields[1])
	}
	if fields[2] != "192.168.1.255" {
		t.Errorf("Broadcast column = %q, want 192.168.1.255", fields[2])
	}
	if fields[6] != "24" {
		t.Errorf("Prefix column = %q, want 24", fields[6])
	}
}

// ---------------------------------------------------------------------------
// renderInfo
// ---------------------------------------------------------------------------

func TestRenderInfo_ContainsFields(t *testing.T) {
	info, err := parseCIDR("192.168.0.0/24")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	result := renderInfo(info)
	for _, want := range []string{"Network", "Broadcast", "Usable", "Hosts", "Prefix", "Mask"} {
		if !strings.Contains(result, want) {
			t.Errorf("renderInfo missing %q", want)
		}
	}
}

func TestRenderInfo_IPv6LargeLabel(t *testing.T) {
	info, err := parseCIDR("2001:db8::/32")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	result := renderInfo(info)
	if !strings.Contains(result, "(very large)") {
		t.Error("IPv6 renderInfo should contain '(very large)'")
	}
}

func TestRenderInfo_IPv4NoLargeLabel(t *testing.T) {
	info, err := parseCIDR("10.0.0.0/8")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	result := renderInfo(info)
	if strings.Contains(result, "(very large)") {
		t.Error("IPv4 renderInfo should not contain '(very large)'")
	}
}

// ---------------------------------------------------------------------------
// listItem
// ---------------------------------------------------------------------------

func TestListItem_Title(t *testing.T) {
	info, err := parseCIDR("10.0.0.0/24")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	item := listItem{*info}
	if item.Title() != info.CIDR {
		t.Errorf("Title() = %q, want %q", item.Title(), info.CIDR)
	}
}

func TestListItem_Description(t *testing.T) {
	info, err := parseCIDR("10.0.0.0/24")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	item := listItem{*info}
	desc := item.Description()
	if !strings.Contains(desc, "/24") {
		t.Errorf("Description() = %q, missing '/24'", desc)
	}
	if !strings.Contains(desc, "254 hosts") {
		t.Errorf("Description() = %q, missing '254 hosts'", desc)
	}
}

func TestListItem_FilterValue(t *testing.T) {
	info, err := parseCIDR("172.16.0.0/12")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	item := listItem{*info}
	if item.FilterValue() != info.CIDR {
		t.Errorf("FilterValue() = %q, want %q", item.FilterValue(), info.CIDR)
	}
}

// ---------------------------------------------------------------------------
// model.calculate (via initialModel)
// ---------------------------------------------------------------------------

func TestModelCalculate_Valid(t *testing.T) {
	m := initialModel()
	m.input.SetValue("192.168.1.0/24")
	m.calculate()
	if m.err != nil {
		t.Fatalf("unexpected error: %v", m.err)
	}
	if m.mainInfo == nil {
		t.Fatal("mainInfo is nil after valid calculation")
	}
	if m.mainInfo.Prefix != 24 {
		t.Errorf("prefix = %d, want 24", m.mainInfo.Prefix)
	}
	if len(m.history) != 1 {
		t.Errorf("history len = %d, want 1", len(m.history))
	}
}

func TestModelCalculate_Invalid(t *testing.T) {
	m := initialModel()
	m.input.SetValue("garbage")
	m.calculate()
	if m.err == nil {
		t.Fatal("expected error for invalid input")
	}
}

func TestModelCalculate_HistoryMax30(t *testing.T) {
	m := initialModel()
	for i := 0; i < 35; i++ {
		m.input.SetValue("10.0.0.0/24")
		m.calculate()
	}
	if len(m.history) != 30 {
		t.Errorf("history len = %d, want 30 (max)", len(m.history))
	}
}

func TestModelCalculate_HistoryOrder(t *testing.T) {
	m := initialModel()
	m.input.SetValue("10.0.0.0/24")
	m.calculate()
	m.input.SetValue("172.16.0.0/16")
	m.calculate()
	if len(m.history) != 2 {
		t.Fatalf("history len = %d, want 2", len(m.history))
	}
	// newest first
	if m.history[0].Prefix != 16 {
		t.Errorf("newest entry prefix = %d, want 16", m.history[0].Prefix)
	}
	if m.history[1].Prefix != 24 {
		t.Errorf("oldest entry prefix = %d, want 24", m.history[1].Prefix)
	}
}

// ---------------------------------------------------------------------------
// model.updateList
// ---------------------------------------------------------------------------

func TestModelUpdateList_History(t *testing.T) {
	m := initialModel()
	m.input.SetValue("10.0.0.0/24")
	m.calculate()
	m.input.SetValue("10.0.1.0/24")
	m.calculate()
	m.currentView = ViewHistory
	m.updateList()
	items := m.list.Items()
	if len(items) != 2 {
		t.Errorf("list items = %d, want 2", len(items))
	}
}

func TestModelUpdateList_Subnets(t *testing.T) {
	m := initialModel()
	info, _ := parseCIDR("10.0.0.0/24")
	m.subnets = []CIDRInfo{*info}
	m.currentView = ViewSubnetSplit
	m.updateList()
	if len(m.list.Items()) != 1 {
		t.Errorf("list items = %d, want 1", len(m.list.Items()))
	}
}

func TestModelUpdateList_VLSMView(t *testing.T) {
	m := initialModel()
	info1, _ := parseCIDR("10.0.0.0/26")
	info2, _ := parseCIDR("10.0.0.64/26")
	m.subnets = []CIDRInfo{*info1, *info2}
	m.currentView = ViewVLSM
	m.updateList()
	if len(m.list.Items()) != 2 {
		t.Errorf("list items = %d, want 2", len(m.list.Items()))
	}
}

// ---------------------------------------------------------------------------
// initialModel
// ---------------------------------------------------------------------------

func TestInitialModel_Defaults(t *testing.T) {
	m := initialModel()
	if m.currentView != ViewMain {
		t.Errorf("currentView = %d, want ViewMain (%d)", m.currentView, ViewMain)
	}
	if m.mainInfo != nil {
		t.Error("mainInfo should be nil initially")
	}
	if len(m.history) != 0 {
		t.Errorf("history should be empty, got %d", len(m.history))
	}
	if len(m.subnets) != 0 {
		t.Errorf("subnets should be empty, got %d", len(m.subnets))
	}
	if m.err != nil {
		t.Errorf("err should be nil, got %v", m.err)
	}
}

// ---------------------------------------------------------------------------
// Update — key handling
// ---------------------------------------------------------------------------

func sendKey(m model, key string) model {
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
	return updated.(model)
}

func sendSpecialKey(m model, key tea.KeyType) model {
	updated, _ := m.Update(tea.KeyMsg{Type: key})
	return updated.(model)
}

func TestUpdate_EnterCalculates(t *testing.T) {
	m := initialModel()
	m.input.SetValue("10.0.0.0/24")
	m = sendSpecialKey(m, tea.KeyEnter)
	if m.mainInfo == nil {
		t.Fatal("mainInfo should be set after enter")
	}
	if m.mainInfo.Prefix != 24 {
		t.Errorf("prefix = %d, want 24", m.mainInfo.Prefix)
	}
}

func TestUpdate_SwitchToSubnetSplit(t *testing.T) {
	m := initialModel()
	m.input.SetValue("10.0.0.0/24")
	m = sendSpecialKey(m, tea.KeyEnter)
	m = sendKey(m, "s")
	if m.currentView != ViewSubnetSplit {
		t.Errorf("view = %d, want ViewSubnetSplit (%d)", m.currentView, ViewSubnetSplit)
	}
}

func TestUpdate_SubnetSplitRequiresMainInfo(t *testing.T) {
	m := initialModel()
	m = sendKey(m, "s")
	if m.currentView != ViewMain {
		t.Errorf("view should remain ViewMain without mainInfo, got %d", m.currentView)
	}
}

func TestUpdate_SwitchToVLSM(t *testing.T) {
	m := initialModel()
	m = sendKey(m, "v")
	if m.currentView != ViewVLSM {
		t.Errorf("view = %d, want ViewVLSM (%d)", m.currentView, ViewVLSM)
	}
}

func TestUpdate_VLSMEnterQueuesPrefixes(t *testing.T) {
	m := initialModel()
	m.input.SetValue("10.0.0.0/16")
	m = sendSpecialKey(m, tea.KeyEnter) // calculate parent
	m = sendKey(m, "v")                 // switch to VLSM
	m.vlsmInput.SetValue("24")
	m = sendSpecialKey(m, tea.KeyEnter) // queue /24
	if len(m.vlsmAlloc) != 1 {
		t.Fatalf("vlsmAlloc len = %d, want 1", len(m.vlsmAlloc))
	}
	if m.vlsmAlloc[0].Prefix != 24 {
		t.Errorf("queued prefix = %d, want 24", m.vlsmAlloc[0].Prefix)
	}
}

func TestUpdate_VLSMAllocate(t *testing.T) {
	m := initialModel()
	m.input.SetValue("192.168.0.0/24")
	m = sendSpecialKey(m, tea.KeyEnter)
	m.vlsmAlloc = []CIDRInfo{{Prefix: 26}, {Prefix: 26}}
	m = sendKey(m, "a")
	if len(m.subnets) != 2 {
		t.Fatalf("subnets len = %d, want 2", len(m.subnets))
	}
	if m.currentView != ViewVLSM {
		t.Errorf("view = %d, want ViewVLSM", m.currentView)
	}
}

func TestUpdate_VLSMAllocateNoParent(t *testing.T) {
	m := initialModel()
	m.vlsmAlloc = []CIDRInfo{{Prefix: 26}}
	m = sendKey(m, "a")
	if len(m.subnets) != 0 {
		t.Error("should not allocate without mainInfo")
	}
}

func TestUpdate_SwitchToHistory(t *testing.T) {
	m := initialModel()
	m.input.SetValue("10.0.0.0/24")
	m = sendSpecialKey(m, tea.KeyEnter)
	m = sendKey(m, "h")
	if m.currentView != ViewHistory {
		t.Errorf("view = %d, want ViewHistory (%d)", m.currentView, ViewHistory)
	}
}

func TestUpdate_HelpView(t *testing.T) {
	m := initialModel()
	m = sendKey(m, "?")
	if m.currentView != ViewHelp {
		t.Errorf("view = %d, want ViewHelp (%d)", m.currentView, ViewHelp)
	}
}

func TestUpdate_EscReturnsToMain(t *testing.T) {
	m := initialModel()
	m = sendKey(m, "v") // go to VLSM
	m = sendSpecialKey(m, tea.KeyEsc)
	if m.currentView != ViewMain {
		t.Errorf("view = %d, want ViewMain after esc", m.currentView)
	}
}

func TestUpdate_EscClearsState(t *testing.T) {
	m := initialModel()
	m.input.SetValue("10.0.0.0/24")
	m = sendSpecialKey(m, tea.KeyEnter)
	m.status = "something"
	m = sendSpecialKey(m, tea.KeyEsc)
	if m.input.Value() != "" {
		t.Errorf("input should be cleared, got %q", m.input.Value())
	}
	if m.status != "" {
		t.Errorf("status should be cleared, got %q", m.status)
	}
	if m.err != nil {
		t.Errorf("err should be nil, got %v", m.err)
	}
}

func TestUpdate_WindowSizeMsg(t *testing.T) {
	m := initialModel()
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = updated.(model)
	if m.width != 120 {
		t.Errorf("width = %d, want 120", m.width)
	}
	if m.height != 40 {
		t.Errorf("height = %d, want 40", m.height)
	}
}

func TestUpdate_CopyWithoutMainInfo(t *testing.T) {
	m := initialModel()
	m = sendKey(m, "c")
	if m.status != "" {
		t.Errorf("status should be empty without mainInfo, got %q", m.status)
	}
}

func TestUpdate_ExportWithoutSubnets(t *testing.T) {
	m := initialModel()
	m = sendKey(m, "e")
	if m.status != "" {
		t.Errorf("status should be empty without subnets, got %q", m.status)
	}
}

func TestUpdate_ExportWithSubnets(t *testing.T) {
	m := initialModel()
	info, _ := parseCIDR("10.0.0.0/24")
	m.subnets = []CIDRInfo{*info}

	// Change to temp directory so export doesn't pollute the repo
	origDir, _ := os.Getwd()
	dir := t.TempDir()
	os.Chdir(dir)
	defer os.Chdir(origDir)

	m = sendKey(m, "e")
	if !strings.Contains(m.status, "Exported to") {
		t.Errorf("status = %q, want 'Exported to ...'", m.status)
	}
}

// ---------------------------------------------------------------------------
// View rendering
// ---------------------------------------------------------------------------

func TestView_MainNoInfo(t *testing.T) {
	m := initialModel()
	m.width = 80
	m.height = 24
	v := m.View()
	if !strings.Contains(v, "CIDR TUI") {
		t.Error("View should contain title")
	}
}

func TestView_MainWithInfo(t *testing.T) {
	m := initialModel()
	m.width = 80
	m.height = 24
	m.input.SetValue("10.0.0.0/24")
	m.calculate()
	v := m.View()
	if !strings.Contains(v, "Network") {
		t.Error("View should contain Network info")
	}
	if !strings.Contains(v, "10.0.0.0") {
		t.Error("View should contain network address")
	}
}

func TestView_WithError(t *testing.T) {
	m := initialModel()
	m.width = 80
	m.height = 24
	m.input.SetValue("garbage")
	m.calculate()
	v := m.View()
	if !strings.Contains(v, "✗") {
		t.Error("View should show error indicator")
	}
}

func TestView_WithStatus(t *testing.T) {
	m := initialModel()
	m.width = 80
	m.height = 24
	m.status = "test status"
	v := m.View()
	if !strings.Contains(v, "test status") {
		t.Error("View should show status message")
	}
}

func TestView_HelpScreen(t *testing.T) {
	m := initialModel()
	m.width = 80
	m.height = 24
	m.currentView = ViewHelp
	v := m.View()
	if !strings.Contains(v, "Help") {
		t.Error("View in ViewHelp should contain help content")
	}
}

func TestView_SubnetSplitView(t *testing.T) {
	m := initialModel()
	m.width = 80
	m.height = 40
	m.currentView = ViewSubnetSplit
	v := m.View()
	if !strings.Contains(v, "CIDR TUI") {
		t.Error("SubnetSplit view should contain title")
	}
	// The list panel is rendered in a border; verify the view changes from main
	if strings.Contains(v, "Network     :") {
		t.Error("SubnetSplit view should not show main calculator info")
	}
}

func TestView_VLSMView(t *testing.T) {
	m := initialModel()
	m.width = 80
	m.height = 40
	m.currentView = ViewVLSM
	v := m.View()
	if !strings.Contains(v, "VLSM Input") {
		t.Error("VLSM view should show VLSM Input label")
	}
	if !strings.Contains(v, "a = allocate") {
		t.Error("VLSM view should show allocate hint")
	}
}

func TestView_HistoryView(t *testing.T) {
	m := initialModel()
	m.width = 80
	m.height = 40
	m.currentView = ViewHistory
	v := m.View()
	if !strings.Contains(v, "CIDR TUI") {
		t.Error("History view should contain title")
	}
	if strings.Contains(v, "Network     :") {
		t.Error("History view should not show main calculator info")
	}
}

func TestView_HelpLine(t *testing.T) {
	m := initialModel()
	m.width = 80
	m.height = 24
	v := m.View()
	if !strings.Contains(v, "enter: calc") {
		t.Error("View should contain help line shortcuts")
	}
}

// ---------------------------------------------------------------------------
// Init
// ---------------------------------------------------------------------------

func TestInit_ReturnsCmd(t *testing.T) {
	m := initialModel()
	cmd := m.Init()
	if cmd == nil {
		t.Error("Init() should return a non-nil command (textinput.Blink)")
	}
}

// ---------------------------------------------------------------------------
// allocateVLSM — IPv6 branch
// ---------------------------------------------------------------------------

func TestAllocateVLSM_IPv6(t *testing.T) {
	parent, err := parseCIDR("2001:db8::/32")
	if err != nil {
		t.Fatalf("parse parent: %v", err)
	}
	alloc, err := allocateVLSM(parent, []int{48, 48})
	if err != nil {
		t.Fatalf("allocateVLSM: %v", err)
	}
	if len(alloc) != 2 {
		t.Fatalf("len = %d, want 2", len(alloc))
	}
	if alloc[0].Prefix != 48 {
		t.Errorf("alloc[0].Prefix = %d, want 48", alloc[0].Prefix)
	}
	if alloc[1].Prefix != 48 {
		t.Errorf("alloc[1].Prefix = %d, want 48", alloc[1].Prefix)
	}
}
