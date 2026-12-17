// Command core-runtime-audit prints the HTTP/MCP runtime cutover inventory
// (RUN-001/002): which legacy capabilities are already backed by Core and
// which gaps block the cutover. It does not switch any runtime.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"hippora/internal/cutover"
)

func main() {
	report := struct {
		HTTPRoutes []cutover.Route   `json:"http_routes"`
		MCPTools   []cutover.MCPTool `json:"mcp_tools"`
		Gaps       []string          `json:"gaps"`
	}{HTTPRoutes: cutover.HTTPRoutes, MCPTools: cutover.MCPTools, Gaps: cutover.Gaps()}
	b, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(b))
	if len(report.Gaps) > 0 {
		fmt.Fprintln(os.Stderr, "cutover blocked: unresolved legacy capabilities")
	}
}
