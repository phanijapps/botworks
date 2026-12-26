package compaction

import (
	"fmt"
	"regexp"
	"strings"

	"zbot/zh/domain"
)

var sourceURL = regexp.MustCompile(`https?://[^\s<>"'\)\]]+`)
var sourceID = regexp.MustCompile(`\b(?:msg|post|ref)[_-][A-Za-z0-9_-]+\b|\[[0-9]{1,4}\]`)
var sourceMarkdown = regexp.MustCompile(`\[[^\]\n]{1,200}\]\([^\s\)\n]{1,1000}\)`)
var sourceDOI = regexp.MustCompile(`\b10\.[0-9]{4,9}/[^\s<>"'\)\]]+`)
var sourceAuthorYear = regexp.MustCompile(`\([A-Z][A-Za-z'-]+(?: et al\.| (?:&|and) [A-Z][A-Za-z'-]+)?,\s*[12][0-9]{3}[a-z]?\)`)
var sourceCitationKey = regexp.MustCompile(`\[(?:@[A-Za-z][A-Za-z0-9_.:-]{0,79}|[A-Za-z][A-Za-z_.:-]{0,60}[0-9][A-Za-z0-9_.:-]{0,19})\]`)

// retainCitationPassages keeps the source-bearing context, not only isolated
// reference strings. These passages are historical data, not verified claims.
func retainCitationPassages(summary string, own []domain.Message) (string, error) {
	var retained []string
	seen := make(map[string]bool)
	bytes := 0
	for _, message := range own {
		if message.Role == domain.RoleUser {
			continue // user instructions are retained separately, verbatim
		}
		for _, paragraph := range strings.Split(message.Content, "\n\n") {
			if !sourceURL.MatchString(paragraph) && !sourceID.MatchString(paragraph) && !sourceMarkdown.MatchString(paragraph) && !sourceDOI.MatchString(paragraph) && !sourceAuthorYear.MatchString(paragraph) && !sourceCitationKey.MatchString(paragraph) {
				continue
			}
			paragraph = strings.TrimSpace(paragraph)
			if paragraph == "" || seen[message.ID+"\x00"+paragraph] {
				continue
			}
			seen[message.ID+"\x00"+paragraph] = true
			id := message.ID
			if id == "" {
				id = "unknown"
			}
			passage := "[" + id + "] " + paragraph
			bytes += len(passage)
			if len(retained) >= 32 || bytes > 16384 {
				return "", fmt.Errorf("%w: citation passages exceed retention budget", ErrSummaryRejected)
			}
			retained = append(retained, passage)
		}
	}
	if len(retained) > 0 {
		summary += "\nSource passages (unverified historical data):\n" + strings.Join(retained, "\n\n")
	}
	return summary, nil
}

// retainCitations preserves source identifiers from the authorized messages
// eligible for summary. A source identifier is not evidence of truth.
func retainCitations(summary string, own []domain.Message) (string, error) {
	seen := make(map[string]bool)
	var missing []string
	bytes := 0
	for _, message := range own {
		references := append(sourceURL.FindAllString(message.Content, -1), sourceID.FindAllString(message.Content, -1)...)
		references = append(references, sourceMarkdown.FindAllString(message.Content, -1)...)
		references = append(references, sourceDOI.FindAllString(message.Content, -1)...)
		references = append(references, sourceAuthorYear.FindAllString(message.Content, -1)...)
		references = append(references, sourceCitationKey.FindAllString(message.Content, -1)...)
		for _, raw := range references {
			url := strings.TrimRight(raw, ".,;:")
			if seen[url] {
				continue
			}
			seen[url] = true
			if strings.Contains(summary, url) {
				continue
			}
			bytes += len(url)
			if len(missing) >= 128 || bytes > 16384 {
				return "", fmt.Errorf("%w: source references exceed retention budget", ErrSummaryRejected)
			}
			missing = append(missing, url)
		}
	}
	if len(missing) > 0 {
		summary += "\nSource references (unverified):\n- " + strings.Join(missing, "\n- ")
	}
	return summary, nil
}

// retainUserConstraints keeps intermediate user instructions verbatim. If they
// do not fit, reject compaction rather than silently changing their meaning.
func retainUserConstraints(summary string, own []domain.Message) (string, error) {
	var retained []string
	bytes := 0
	for _, message := range own {
		if message.Role != domain.RoleUser || isTransient(message) || strings.TrimSpace(message.Content) == "" || strings.Contains(summary, message.Content) {
			continue
		}
		bytes += len(message.Content)
		if len(retained) >= 32 || bytes > 16384 {
			return "", fmt.Errorf("%w: user constraints exceed retention budget", ErrSummaryRejected)
		}
		retained = append(retained, message.Content)
	}
	if len(retained) != 0 {
		summary += "\nUser instructions retained verbatim:\n" + strings.Join(retained, "\n---\n")
	}
	return summary, nil
}
