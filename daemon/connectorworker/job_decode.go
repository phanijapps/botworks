package connectorworker

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"unicode/utf8"

	api "zbot/daemon/server/apigen/worker"
)

const jobBodyLimit = 8192

var leaseToken = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

func readJobJSON[T any](w http.ResponseWriter, r *http.Request) (value T, code api.ConnectorWorkerProblemCode) {
	media, parameters, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || !utf8Media(parameters) {
		return value, api.UnsupportedMediaType
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, jobBodyLimit))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return value, api.PayloadTooLarge
	}
	if err != nil || checkDocument(raw, true) != nil || !validUnicodeEscapes(raw) || !checkFieldNames(raw, reflect.TypeFor[T]()) {
		return value, api.InvalidInput
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return value, api.InvalidInput
	}
	if attempt, exists := fields["attempt"]; exists {
		number, ok := protocolVersion(attempt)
		if !ok {
			return value, api.InvalidInput
		}
		fields["attempt"] = json.RawMessage(strconv.FormatInt(number, 10))
		raw, err = json.Marshal(fields)
		if err != nil {
			return value, api.InvalidInput
		}
	}
	if json.Unmarshal(raw, &value) != nil {
		return value, api.InvalidInput
	}
	return value, ""
}

func validJobProof(proof jobProof) bool {
	return positive(proof.attempt) && leaseToken.MatchString(proof.token)
}

func validOptionalID(value *string) bool { return value == nil || providerID(*value) }

func validDetail(detail *string) bool {
	return detail == nil || *detail != "" && utf8.RuneCountInString(*detail) <= 512
}

func executionReport(input api.ConnectorWorkerResult) (jobReport, bool) {
	report := jobReport{proof: jobProof{input.Attempt, input.LeaseToken}, mode: executeMode, outcome: string(input.Outcome),
		receipt: derefJobField(input.ProviderReceiptId), evidence: derefJobField(input.NoEffectEvidenceRef), digest: digestReport(input), detail: input.Detail != nil}
	if input.Result != nil {
		report.result = *input.Result
	}
	if !validJobProof(report.proof) || !input.Outcome.Valid() || !validOptionalID(input.ProviderReceiptId) ||
		!validOptionalID(input.NoEffectEvidenceRef) || !validDetail(input.Detail) {
		return report, false
	}
	if report.outcome == "succeeded" {
		return report, (input.Result == nil || input.ProviderReceiptId == nil) && input.ErrorCode == nil && input.Detail == nil && input.NoEffectEvidenceRef == nil
	}
	return report, input.Result == nil && input.ErrorCode != nil && identifier.MatchString(*input.ErrorCode) && input.ProviderReceiptId == nil &&
		(report.outcome == "retryable") == (input.NoEffectEvidenceRef != nil)
}

func reconciliationReport(input api.ConnectorWorkerReconciliation) (jobReport, bool) {
	report := jobReport{proof: jobProof{input.Attempt, input.LeaseToken}, mode: reconcileMode, outcome: string(input.Outcome),
		receipt: derefJobField(input.ProviderReceiptId), evidence: derefJobField(input.EvidenceRef), digest: digestReport(input)}
	if !validJobProof(report.proof) || !input.Outcome.Valid() || !validOptionalID(input.ProviderReceiptId) ||
		!validOptionalID(input.EvidenceRef) || !validDetail(input.Detail) {
		return report, false
	}
	return report, (report.outcome == "inconclusive" || input.EvidenceRef != nil) &&
		(report.outcome == "confirmed_succeeded" || input.ProviderReceiptId == nil)
}

func derefJobField(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
