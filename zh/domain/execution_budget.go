// Execution budgets that are pure constants.

package domain

import (
	"time"
)

// SourceReuseTTL bounds reuse of an approved retrieved source across calls.
const SourceReuseTTL = 30 * time.Second
