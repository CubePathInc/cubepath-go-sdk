package cubepath

import (
	"context"
	"net/http"
)

// The metrics of a managed database are read through the public GraphQL API (ManagedDatabase.metrics) and given
// back in the shape of the REST route: series by name, each point [unix seconds, value].

const mdbMetricsQuery = `query ManagedDatabaseMetrics($uuid: ID!, $range: TimeRange!, $metrics: [String!]) { managedDatabase(uuid: $uuid) { metrics(range: $range, metrics: $metrics) { ` + k8sMetricsFields + ` } } }`

func (s *managedDatabaseService) GetMetrics(ctx context.Context, uuid string, opts *ManagedDatabaseMetricsOptions) (*ManagedDatabaseMetrics, error) {
	timeRange := ""
	var names []string
	if opts != nil {
		timeRange, names = opts.TimeRange, opts.Metrics
	}
	rng, err := k8sRange(timeRange)
	if err != nil {
		return nil, err
	}
	vars := map[string]interface{}{"uuid": uuid, "range": rng}
	if len(names) > 0 {
		vars["metrics"] = names
	}
	var data struct {
		Database *struct {
			Metrics gqlMetrics `json:"metrics"`
		} `json:"managedDatabase"`
	}
	if err := s.client.graphQL(ctx, mdbMetricsQuery, vars, &data); err != nil {
		return nil, err
	}
	if data.Database == nil {
		return nil, &APIError{StatusCode: http.StatusNotFound, Message: http.StatusText(http.StatusNotFound), Detail: "Managed database not found"}
	}
	m := data.Database.Metrics
	out := &ManagedDatabaseMetrics{Start: m.Start, End: m.End, Step: m.Step, Metrics: map[string][][2]float64{}}
	addSeries(out.Metrics, "", m.Series, func(_ string, v float64) float64 { return v })
	return out, nil
}
