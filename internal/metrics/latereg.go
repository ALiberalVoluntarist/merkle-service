package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
)

// Late registration recovery outcomes. OutcomeDelivered is shared with the
// callback metrics: the registration was served from its mined mark.
const (
	// OutcomeNotMined: the record carried no mined mark (an ordinary, timely
	// registration).
	OutcomeNotMined = "not_mined"
	// OutcomePublishFailed: the mark was present but the STUMP/BLOCK_PROCESSED
	// publish to the callback topic failed; the registration itself succeeded.
	OutcomePublishFailed = "publish_failed"
	// OutcomeDisabled: the mark was present but recovery is switched off or
	// the api-server has no callback producer.
	OutcomeDisabled = "disabled"
	// OutcomeRaceDelivered: a registration that landed while its subtree was
	// being processed was found by the worker's post-mark re-read and served.
	OutcomeRaceDelivered = "race_delivered"
)

// LateRegistrationTotal counts /watch registrations for txids whose block
// was already processed (late registrations), by how they were handled.
var LateRegistrationTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "merkle_late_registration_total",
		Help: "Registrations whose txid was already mined when they arrived, classified by outcome.",
	},
	[]string{labelOutcome},
)

func init() {
	Registry.MustRegister(
		LateRegistrationTotal,
	)
}

// IncLateRegistration records one late-registration outcome.
func IncLateRegistration(outcome string) {
	LateRegistrationTotal.WithLabelValues(outcome).Inc()
}
