package cubepath

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// The DDoS traffic capture and its statistics are read through the public GraphQL API.

const ddosCaptureQuery = `query DdosTrafficCapture($filter: DdosCaptureFilter!) { ddosTrafficCapture(filter: $filter) { tsUs node srcIp dstIp srcCountry srcPort dstPort protocol mitigationName isDrop packetLen ttl sampleRate tcpFlags icmpType icmpCode payloadLen payload } }`

const ddosStatsQuery = `query DdosTrafficStats($filter: DdosStatsFilter!) { ddosTrafficStats(filter: $filter) { intervalSeconds scrubber { ts passCount dropCount passBytes dropBytes } } }`

// ddosIntervals maps the interval names of the REST route to the DdosInterval enum.
var ddosIntervals = map[string]string{"10s": "S10", "30s": "S30", "1m": "M1", "5m": "M5", "15m": "M15", "1h": "H1"}

// ddosISO is the text REST gave for a time: ISO 8601 UTC with a +00:00 offset.
func ddosISO(t time.Time, layout string) string {
	return t.UTC().Format(layout) + "+00:00"
}

func upperAll(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.ToUpper(s)
	}
	return out
}

// ceilUnix is the Unix second at or after t: the window of the REST routes ended at the exact instant, so a
// fraction of a second still reaches the packets of that last second.
func ceilUnix(t time.Time) int64 {
	s := t.Unix()
	if t.Nanosecond() > 0 {
		s++
	}
	return s
}

func (s *ddosMitigationService) QueryTrafficCapture(ctx context.Context, req *DDoSTrafficCaptureRequest) (*DDoSTrafficCapture, error) {
	if req == nil {
		return nil, badParam("the traffic capture request is required")
	}
	f := map[string]interface{}{
		"startTime":     req.StartTime.Unix(),
		"endTime":       ceilUnix(req.EndTime),
		"destinationIp": req.DestinationIP,
	}
	set := func(key string, v interface{}, ok bool) {
		if ok {
			f[key] = v
		}
	}
	set("includeSrcIps", req.IncludeSrcIPs, len(req.IncludeSrcIPs) > 0)
	set("excludeSrcIps", req.ExcludeSrcIPs, len(req.ExcludeSrcIPs) > 0)
	set("includeSrcPorts", req.IncludeSrcPorts, len(req.IncludeSrcPorts) > 0)
	set("excludeSrcPorts", req.ExcludeSrcPorts, len(req.ExcludeSrcPorts) > 0)
	set("includeDstPorts", req.IncludeDstPorts, len(req.IncludeDstPorts) > 0)
	set("excludeDstPorts", req.ExcludeDstPorts, len(req.ExcludeDstPorts) > 0)
	set("minSrcPort", req.MinSrcPort, req.MinSrcPort != nil)
	set("maxSrcPort", req.MaxSrcPort, req.MaxSrcPort != nil)
	set("minDstPort", req.MinDstPort, req.MinDstPort != nil)
	set("maxDstPort", req.MaxDstPort, req.MaxDstPort != nil)
	set("includeProtocols", upperAll(req.IncludeProtocols), len(req.IncludeProtocols) > 0)
	set("excludeProtocols", upperAll(req.ExcludeProtocols), len(req.ExcludeProtocols) > 0)
	set("includeActions", upperAll(req.IncludeActions), len(req.IncludeActions) > 0)
	set("excludeActions", upperAll(req.ExcludeActions), len(req.ExcludeActions) > 0)
	set("includeTcpFlags", upperAll(req.IncludeTCPFlags), len(req.IncludeTCPFlags) > 0)
	set("excludeTcpFlags", upperAll(req.ExcludeTCPFlags), len(req.ExcludeTCPFlags) > 0)
	set("minPacketLen", req.MinPacketLen, req.MinPacketLen != nil)
	set("maxPacketLen", req.MaxPacketLen, req.MaxPacketLen != nil)
	set("minTtl", req.MinTTL, req.MinTTL != nil)
	set("maxTtl", req.MaxTTL, req.MaxTTL != nil)
	set("hasPayload", req.HasPayload, req.HasPayload != nil)
	set("limit", req.Limit, req.Limit > 0)

	var data struct {
		Packets []struct {
			TsUs           int64   `json:"tsUs"`
			Node           *string `json:"node"`
			SrcIP          string  `json:"srcIp"`
			DstIP          string  `json:"dstIp"`
			SrcCountry     string  `json:"srcCountry"`
			SrcPort        int     `json:"srcPort"`
			DstPort        int     `json:"dstPort"`
			Protocol       string  `json:"protocol"`
			MitigationName *string `json:"mitigationName"`
			IsDrop         bool    `json:"isDrop"`
			PacketLen      int     `json:"packetLen"`
			TTL            int     `json:"ttl"`
			SampleRate     *int    `json:"sampleRate"`
			TCPFlags       *string `json:"tcpFlags"`
			ICMPType       *int    `json:"icmpType"`
			ICMPCode       *int    `json:"icmpCode"`
			PayloadLen     *int    `json:"payloadLen"`
			Payload        *string `json:"payload"`
		} `json:"ddosTrafficCapture"`
	}
	if err := s.client.graphQL(ctx, ddosCaptureQuery, map[string]interface{}{"filter": f}, &data); err != nil {
		return nil, err
	}
	// The query is in whole seconds; the REST routes kept only the packets inside the exact window.
	low, high := req.StartTime.UnixMicro(), req.EndTime.UnixMicro()
	inside := data.Packets[:0]
	for _, p := range data.Packets {
		if low <= p.TsUs && p.TsUs <= high {
			inside = append(inside, p)
		}
	}
	data.Packets = inside
	out := &DDoSTrafficCapture{
		StartTime: ddosISO(req.StartTime, "2006-01-02T15:04:05"),
		EndTime:   ddosISO(req.EndTime, "2006-01-02T15:04:05"),
		TotalLogs: len(data.Packets),
		Logs:      make([]DDoSTrafficLog, 0, len(data.Packets)),
	}
	for _, p := range data.Packets {
		action := "PASS"
		if p.IsDrop {
			action = "DROP"
		}
		var country *string
		if p.SrcCountry != "" {
			country = &p.SrcCountry
		}
		payload := p.Payload
		if payload != nil && *payload == "" {
			payload = nil
		}
		out.Logs = append(out.Logs, DDoSTrafficLog{
			Timestamp: ddosISO(time.UnixMicro(p.TsUs), "2006-01-02T15:04:05.000000"),
			Node:      p.Node, SrcIP: p.SrcIP, DstIP: p.DstIP, SrcPort: p.SrcPort, DstPort: p.DstPort,
			Protocol: p.Protocol, Action: action, MitigationName: p.MitigationName, IsDrop: p.IsDrop,
			PacketLen: p.PacketLen, TTL: p.TTL, SampleRate: p.SampleRate, TCPFlags: p.TCPFlags,
			ICMPType: p.ICMPType, ICMPCode: p.ICMPCode, SrcCountry: country, PayloadLen: p.PayloadLen, Payload: payload,
		})
	}
	return out, nil
}

func (s *ddosMitigationService) GetTrafficStats(ctx context.Context, req *DDoSTrafficStatsRequest) (*DDoSTrafficStats, error) {
	if req == nil {
		return nil, badParam("the traffic stats request is required")
	}
	interval := req.Interval
	if interval == "" {
		interval = "1m"
	}
	enum, ok := ddosIntervals[interval]
	if !ok {
		return nil, &APIError{StatusCode: http.StatusBadRequest, Message: http.StatusText(http.StatusBadRequest),
			Detail: "interval must be 10s, 30s, 1m, 5m, 15m or 1h"}
	}
	f := map[string]interface{}{
		"startTime": req.StartTime.Unix(),
		"endTime":   ceilUnix(req.EndTime),
		"interval":  enum,
	}
	if len(req.DestinationIPs) > 0 {
		f["destinationIps"] = req.DestinationIPs
	}
	var data struct {
		Stats struct {
			IntervalSeconds int `json:"intervalSeconds"`
			Scrubber        []struct {
				TS        int64 `json:"ts"`
				PassCount int64 `json:"passCount"`
				DropCount int64 `json:"dropCount"`
				PassBytes int64 `json:"passBytes"`
				DropBytes int64 `json:"dropBytes"`
			} `json:"scrubber"`
		} `json:"ddosTrafficStats"`
	}
	if err := s.client.graphQL(ctx, ddosStatsQuery, map[string]interface{}{"filter": f}, &data); err != nil {
		return nil, err
	}
	secs := float64(data.Stats.IntervalSeconds)
	pps := func(n int64) float64 {
		if secs <= 0 {
			return 0
		}
		return round(float64(n)/secs, 2)
	}
	out := &DDoSTrafficStats{
		StartTime: ddosISO(req.StartTime, "2006-01-02T15:04:05"),
		EndTime:   ddosISO(req.EndTime, "2006-01-02T15:04:05"),
		Interval:  interval,
		Buckets:   make([]DDoSTrafficStatsBucket, 0, len(data.Stats.Scrubber)),
	}
	for _, b := range data.Stats.Scrubber {
		out.TotalPass += b.PassCount
		out.TotalDrop += b.DropCount
		out.Buckets = append(out.Buckets, DDoSTrafficStatsBucket{
			Timestamp: ddosISO(time.Unix(b.TS, 0), "2006-01-02T15:04:05"),
			PassCount: b.PassCount, DropCount: b.DropCount, PassBytes: b.PassBytes, DropBytes: b.DropBytes,
			PassPPS: pps(b.PassCount), DropPPS: pps(b.DropCount),
		})
	}
	return out, nil
}
