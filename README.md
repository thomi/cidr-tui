# cidr-tui

A terminal UI for network engineers to explore CIDR blocks, plan variable-length subnets, and export results—without leaving the shell.

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea), [Bubbles](https://github.com/charmbracelet/bubbles), and [Lip Gloss](https://github.com/charmbracelet/lipgloss).

## Features

- **CIDR calculator** — Parse `192.168.1.0/24` or a bare IPv4 address (treated as `/32`). Shows network, broadcast, usable range, mask, and host counts.
- **IPv4 and IPv6** — Host math uses `math/big` so large IPv6 ranges do not overflow.
- **VLSM planner** — Queue child prefix lengths, then allocate non-overlapping subnets inside the current parent network.
- **History** — Keeps the last 30 calculations for quick recall.
- **CSV export** — Write subnet results to `cidr_export_YYYYMMDD_HHMMSS.csv` in the current directory.
- **Clipboard** — Copy the active CIDR string with one keypress (requires a system clipboard helper on Linux; see below).
- **In-app help** — Press `?` for shortcuts and usage tips.

## Requirements

- Go 1.25 or newer
- A terminal that supports alternate screen mode
- **Linux clipboard (optional):** `xclip` or `wl-clipboard` for the copy shortcut

## Install

From a clone:

```bash
git clone https://github.com/thomi/cidr-tui.git
cd cidr-tui
go build -o cidr-tui .
```

Or install directly:

```bash
go install github.com/thomi/cidr-tui@latest
```

## Usage

```bash
./cidr-tui
```

Type a CIDR or IP in the input field and press **Enter** to calculate.

### Example inputs

| Input | Meaning |
|-------|---------|
| `192.168.10.0/24` | Standard IPv4 network |
| `10.0.0.0/16` | Larger IPv4 block |
| `2001:db8::/32` | IPv6 network |
| `10.1.2.3` | Single IPv4 host (`/32`) |

### Keyboard shortcuts

| Key | Action |
|-----|--------|
| `Enter` | Calculate (main view) or add a VLSM prefix (VLSM view) |
| `s` | Open subnet split list view |
| `v` | VLSM mode — enter child prefix lengths |
| `a` | Run VLSM allocation from queued prefixes |
| `h` | Show calculation history |
| `c` | Copy current CIDR to clipboard |
| `e` | Export `subnets` to CSV |
| `?` | Help screen |
| `Esc` | Clear input and return to main view |
| `q` | Quit |

In list views (history, VLSM results, subnet split), use **↑** / **↓** to move and **Enter** to load a row into the main calculator.

### VLSM workflow

1. Calculate a parent network on the main screen (e.g. `192.168.0.0/16`).
2. Press **`v`** to enter VLSM mode.
3. Type a child prefix (e.g. `24`) and press **Enter** for each subnet you need.
4. Press **`a`** to allocate. Results appear in the list.
5. Press **`e`** to export the allocation to CSV.

### CSV columns

`CIDR`, `Network`, `Broadcast`, `First Usable`, `Last Usable`, `Usable Hosts`, `Prefix`

## Limitations

- **VLSM / stepping** is optimized for IPv4; IPv6 uses a simplified address increment.
- **Subnet split** (`s`) opens the results list UI; use **VLSM** (`v` / `a`) to populate subnets today.
- IPv4 usable-host counts exclude network and broadcast addresses on prefixes `/30` and wider (standard LAN convention).

## Development

```bash
go build ./...
go vet ./...
go run .
```

## License

No license file is included yet. Add one before redistributing.
