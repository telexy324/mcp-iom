package provider

import (
	"bank-ops-mcp/internal/model"
	"fmt"
)

// No monitoring API contract was supplied. Unknown alert data must not become empty success.
func adaptAlerts([]byte) (model.AlertResult, error) {
	return model.AlertResult{}, fmt.Errorf("upstream_adapter_not_configured")
}
