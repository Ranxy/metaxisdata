package metrics

import (
	"strings"

	"github.com/prometheus/client_golang/prometheus"
)

// reportMetrics instruments the report surface: what was created and how the
// read paths are used. Report ids, agent ids and titles never enter a label; the
// labels are the source enum, the sharing scope, the viewer kind and the read
// result, all bounded sets.
type reportMetrics struct {
	created           *prometheus.CounterVec
	shared            *prometheus.CounterVec
	publicLinkCreated prometheus.Counter
	publicRead        *prometheus.CounterVec
	contentRead       *prometheus.CounterVec
}

func newReportMetrics() reportMetrics {
	return reportMetrics{
		created: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "report",
			Name:      "created_total",
			Help:      "Durable reports created, by source.",
		}, []string{"source"}),
		shared: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "report",
			Name:      "shared_total",
			Help:      "Report sharing writes, by scope.",
		}, []string{"scope"}),
		publicLinkCreated: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "report",
			Name:      "public_link_created_total",
			Help:      "Anonymous report links created or rotated.",
		}),
		publicRead: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "report",
			Name:      "public_read_total",
			Help:      "Anonymous report reads by result.",
		}, []string{"result"}),
		contentRead: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "report",
			Name:      "content_read_total",
			Help:      "Signed-in report content reads by viewer kind.",
		}, []string{"viewer"}),
	}
}

func (m reportMetrics) collectors() []prometheus.Collector {
	return []prometheus.Collector{
		m.created,
		m.shared,
		m.publicLinkCreated,
		m.publicRead,
		m.contentRead,
	}
}

// ObserveReportCreated records one durable report creation.
func (m *Metrics) ObserveReportCreated(source string) {
	if m == nil {
		return
	}
	m.Report.created.WithLabelValues(reportSourceLabel(source)).Inc()
}

// ObserveReportShared records one sharing write by its scope.
func (m *Metrics) ObserveReportShared(scope string) {
	if m == nil {
		return
	}
	m.Report.shared.WithLabelValues(reportShareScopeLabel(scope)).Inc()
}

// ObserveReportPublicLinkCreated records one public link creation or rotation.
func (m *Metrics) ObserveReportPublicLinkCreated() {
	if m == nil {
		return
	}
	m.Report.publicLinkCreated.Inc()
}

// ObserveReportPublicRead records one anonymous read by result.
func (m *Metrics) ObserveReportPublicRead(result string) {
	if m == nil {
		return
	}
	m.Report.publicRead.WithLabelValues(reportReadResultLabel(result)).Inc()
}

// ObserveReportContentRead records one signed-in content read by viewer.
func (m *Metrics) ObserveReportContentRead(viewer string) {
	if m == nil {
		return
	}
	m.Report.contentRead.WithLabelValues(reportViewerLabel(viewer)).Inc()
}

func reportSourceLabel(source string) string {
	switch strings.ToUpper(strings.TrimSpace(source)) {
	case "AGENT":
		return "agent"
	case "SYSTEM":
		return "system"
	case "USER":
		return "user"
	default:
		return "other"
	}
}

func reportShareScopeLabel(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "member", "workspace":
		return strings.ToLower(strings.TrimSpace(scope))
	default:
		return "other"
	}
}

func reportReadResultLabel(result string) string {
	switch strings.ToLower(strings.TrimSpace(result)) {
	case "ok", "not-found", "throttled", "error":
		return strings.ToLower(strings.TrimSpace(result))
	default:
		return "other"
	}
}

func reportViewerLabel(viewer string) string {
	switch strings.ToLower(strings.TrimSpace(viewer)) {
	case "markdown", "html", "download":
		return strings.ToLower(strings.TrimSpace(viewer))
	default:
		return "other"
	}
}
