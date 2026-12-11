package cubepath

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
)

// The metrics of a Kubernetes cluster and of its nodes are read through the public GraphQL API and given back
// in the shape of the REST routes: series by name, each point [unix seconds, value].

const k8sMetricsFields = `start end step series { name unit points { ts value } }`

const k8sClusterMetricsQuery = `query KubernetesMetrics($uuid: ID!, $range: TimeRange!) { kubernetesCluster(uuid: $uuid) { metrics(range: $range) { ` + k8sMetricsFields + ` } } }`

const k8sNodeMetricsQuery = `query KubernetesNodeMetrics($uuid: ID!, $range: TimeRange!) { kubernetesCluster(uuid: $uuid) { nodes { name allocatable { cpuM } metrics(range: $range) { ` + k8sMetricsFields + ` } vps { metrics(range: $range) { series { name unit points { ts value } } } } } } }`

// k8sRanges maps the time ranges of the REST routes to the TimeRange enum.
var k8sRanges = map[string]string{
	"1h": "H1", "3h": "H3", "6h": "H6", "12h": "H12", "24h": "H24", "3d": "D3", "7d": "D7", "30d": "D30",
}

// k8sRange is the TimeRange of a REST time_range ("" is the default hour). A TimeRange name is taken as is.
func k8sRange(timeRange string) (string, error) {
	if timeRange == "" {
		return "H1", nil
	}
	if r, ok := k8sRanges[strings.ToLower(timeRange)]; ok {
		return r, nil
	}
	for _, r := range k8sRanges {
		if r == strings.ToUpper(timeRange) {
			return r, nil
		}
	}
	return "", &APIError{StatusCode: http.StatusBadRequest, Message: http.StatusText(http.StatusBadRequest),
		Detail: fmt.Sprintf("time_range must be one of 1h, 3h, 6h, 12h, 24h, 3d, 7d or 30d, got %q", timeRange)}
}

type gqlSeries struct {
	Name   string `json:"name"`
	Unit   string `json:"unit"`
	Points []struct {
		TS    int64   `json:"ts"`
		Value float64 `json:"value"`
	} `json:"points"`
}

type gqlMetrics struct {
	Start  int64       `json:"start"`
	End    int64       `json:"end"`
	Step   int         `json:"step"`
	Series []gqlSeries `json:"series"`
}

// addSeries puts the series in the REST map under prefix+name, converting each point with scale.
func addSeries(into map[string][][2]float64, prefix string, series []gqlSeries, scale func(name string, v float64) float64) {
	for _, s := range series {
		pts := make([][2]float64, 0, len(s.Points))
		for _, p := range s.Points {
			pts = append(pts, [2]float64{float64(p.TS), scale(s.Name, p.Value)})
		}
		into[prefix+s.Name] = pts
	}
}

func (s *kubernetesService) GetMetrics(ctx context.Context, clusterUUID, timeRange string) (*KubernetesMetrics, error) {
	rng, err := k8sRange(timeRange)
	if err != nil {
		return nil, err
	}
	var data struct {
		Cluster *struct {
			Metrics gqlMetrics `json:"metrics"`
		} `json:"kubernetesCluster"`
	}
	if err := s.client.graphQL(ctx, k8sClusterMetricsQuery, map[string]interface{}{"uuid": clusterUUID, "range": rng}, &data); err != nil {
		return nil, err
	}
	if data.Cluster == nil {
		return nil, &APIError{StatusCode: http.StatusNotFound, Message: http.StatusText(http.StatusNotFound), Detail: "Kubernetes cluster not found"}
	}
	m := data.Cluster.Metrics
	out := &KubernetesMetrics{Start: m.Start, End: m.End, Step: m.Step, Metrics: map[string][][2]float64{}}
	addSeries(out.Metrics, "", m.Series, func(_ string, v float64) float64 { return v })
	return out, nil
}

// GetNodeMetrics answers the series of the kubelet of the node as the REST route named them: ready, cpu_m
// (millicores, the cpu_usage ratio times the allocatable CPU of the node) and mem_bytes, plus the series of the
// server behind the node with the prefix vps_.
func (s *kubernetesService) GetNodeMetrics(ctx context.Context, clusterUUID, nodeName, timeRange string) (*KubernetesMetrics, error) {
	rng, err := k8sRange(timeRange)
	if err != nil {
		return nil, err
	}
	var data struct {
		Cluster *struct {
			Nodes []struct {
				Name        string `json:"name"`
				Allocatable *struct {
					CPUM int `json:"cpuM"`
				} `json:"allocatable"`
				Metrics gqlMetrics `json:"metrics"`
				VPS     *struct {
					Metrics struct {
						Series []gqlSeries `json:"series"`
					} `json:"metrics"`
				} `json:"vps"`
			} `json:"nodes"`
		} `json:"kubernetesCluster"`
	}
	if err := s.client.graphQL(ctx, k8sNodeMetricsQuery, map[string]interface{}{"uuid": clusterUUID, "range": rng}, &data); err != nil {
		return nil, err
	}
	if data.Cluster == nil {
		return nil, &APIError{StatusCode: http.StatusNotFound, Message: http.StatusText(http.StatusNotFound), Detail: "Kubernetes cluster not found"}
	}
	for _, n := range data.Cluster.Nodes {
		if n.Name != nodeName {
			continue
		}
		out := &KubernetesMetrics{Start: n.Metrics.Start, End: n.Metrics.End, Step: n.Metrics.Step, Metrics: map[string][][2]float64{}}
		var kubelet []gqlSeries
		for _, sr := range n.Metrics.Series {
			switch sr.Name {
			case "cpu_usage":
				// Without the allocatable CPU of the node the ratio cannot go back to millicores.
				if n.Allocatable == nil {
					continue
				}
				sr.Name = "cpu_m"
			case "memory_usage":
				sr.Name = "mem_bytes"
			}
			kubelet = append(kubelet, sr)
		}
		cpuM := 0.0
		if n.Allocatable != nil {
			cpuM = float64(n.Allocatable.CPUM)
		}
		addSeries(out.Metrics, "", kubelet, func(name string, v float64) float64 {
			if name == "cpu_m" {
				return math.Round(v*cpuM*1e6) / 1e6
			}
			return v
		})
		if n.VPS != nil {
			addSeries(out.Metrics, "vps_", n.VPS.Metrics.Series, func(_ string, v float64) float64 { return v })
		}
		return out, nil
	}
	return nil, &APIError{StatusCode: http.StatusNotFound, Message: http.StatusText(http.StatusNotFound), Detail: fmt.Sprintf("node %q not found in the cluster", nodeName)}
}
