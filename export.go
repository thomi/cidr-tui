package main

import (
	"encoding/csv"
	"os"
)

// csvHeader is the column header used for all CIDR CSV exports.
var csvHeader = []string{"CIDR", "Network", "Broadcast", "First Usable", "Last Usable", "Usable Hosts", "Prefix"}

// exportToCSV writes a header row and one row per CIDRInfo to filename.
func exportToCSV(items []CIDRInfo, filename string) (retErr error) {
	f, err := os.Create(filename)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); retErr == nil {
			retErr = closeErr
		}
	}()

	w := csv.NewWriter(f)

	if err := w.Write(csvHeader); err != nil {
		return err
	}

	for _, item := range items {
		if err := w.Write(item.Row()); err != nil {
			return err
		}
	}

	w.Flush()
	return w.Error()
}
