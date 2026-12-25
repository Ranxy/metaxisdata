package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// linkPreviewMetrics instruments Feishu link-preview callbacks and refresh
// work. Labels stay bounded: results are a closed set, kinds are the two
// resources the feature serves, and no user, URL, token or resource id is a
// label.
type linkPreviewMetrics struct {
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	inflight prometheus.Gauge
	refresh  *prometheus.CounterVec
}

func newLinkPreviewMetrics() linkPreviewMetrics {
	return linkPreviewMetrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "feishu_link_preview",
			Name:      "requests_total",
			Help:      "Feishu link-preview callbacks by result and resource kind.",
		}, []string{"result", "kind"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace,
			Subsystem: "feishu_link_preview",
			Name:      "duration_seconds",
			Help:      "Time spent resolving one Feishu link-preview callback, by resource kind.",
			Buckets:   []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5},
		}, []string{"kind"}),
		inflight: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "feishu_link_preview",
			Name:      "inflight",
			Help:      "Feishu link-preview callbacks currently resolving.",
		}),
		refresh: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "feishu_link_preview",
			Name:      "refresh_total",
			Help:      "Feishu link-preview token refresh attempts by outcome.",
		}, []string{"outcome"}),
	}
}

func (m linkPreviewMetrics) collectors() []prometheus.Collector {
	return []prometheus.Collector{
		m.requests,
		m.duration,
		m.inflight,
		m.refresh,
	}
}

// ObserveFeishuLinkPreview records one callback's outcome, resource kind and
// duration.
func (m *Metrics) ObserveFeishuLinkPreview(outcome, kind string, duration time.Duration) {
	if m == nil {
		return
	}
	kind = linkPreviewKindValue(kind)
	m.LinkPreview.requests.WithLabelValues(linkPreviewResultValue(outcome), kind).Inc()
	m.LinkPreview.duration.WithLabelValues(kind).Observe(duration.Seconds())
}

// AddFeishuLinkPreviewInflight adjusts the callback concurrency gauge.
func (m *Metrics) AddFeishuLinkPreviewInflight(delta int) {
	if m == nil {
		return
	}
	m.LinkPreview.inflight.Add(float64(delta))
}

// ObserveFeishuLinkPreviewRefresh records one refresh attempt outcome.
func (m *Metrics) ObserveFeishuLinkPreviewRefresh(outcome string) {
	if m == nil {
		return
	}
	m.LinkPreview.refresh.WithLabelValues(linkPreviewRefreshValue(outcome)).Inc()
}

func linkPreviewResultValue(outcome string) string {
	switch outcome {
	case "ok", "unlinked", "denied", "unknown", "error", "timeout", "overloaded":
		return outcome
	default:
		return "error"
	}
}

func linkPreviewKindValue(kind string) string {
	switch kind {
	case "issue", "report":
		return kind
	default:
		return "other"
	}
}

func linkPreviewRefreshValue(outcome string) string {
	switch outcome {
	case "refreshed", "failed", "skipped":
		return outcome
	default:
		return "failed"
	}
}
