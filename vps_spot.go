package cubepath

import (
	"net/url"
	"strconv"
)

// Interruption states a customer sees. The internal failed state never reaches the API: an
// interruption that could not be carried out shows as cancelled.
const (
	SpotStateNotified            = "notified"
	SpotStateCompleted           = "completed"
	SpotStateCompletedByCustomer = "completed_by_customer"
	SpotStateCancelled           = "cancelled"
	SpotRiskNormal               = "normal"
	SpotRiskElevated             = "elevated"
	SpotInterruptionActionDelete = "delete"
)

// Types of the spot events sent to the webhooks (SpotEvent.Type). Delivery order is not
// guaranteed: the source of truth is SpotEventData.Interruption.State together with CreatedAt.
const (
	SpotEventInterruptionNotice    = "vps.spot.interruption_notice"
	SpotEventInterrupted           = "vps.spot.interrupted"
	SpotEventInterruptionRisk      = "vps.spot.interruption_risk"
	SpotEventInterruptionCancelled = "vps.spot.interruption_cancelled"
)

// VPSSpot is the spot block of a VPS. It is nil in VPS.Spot when the server is not a spot
// instance.
type VPSSpot struct {
	// Interruption is the open interruption notice, nil when there is none.
	Interruption *SpotInterruptionNotice `json:"interruption"`
	// InterruptionRisk is "normal" or "elevated" (the capacity of the server is getting short
	// and an interruption is more likely soon).
	InterruptionRisk string `json:"interruption_risk"`
}

// SpotInterruptionNotice is the open interruption of a spot VPS. The server is deleted at
// ActionAt (a graceful ACPI shutdown is sent then) and at the latest at HardStopAt. Times are
// ISO 8601 UTC.
type SpotInterruptionNotice struct {
	ID         string `json:"id"`
	Action     string `json:"action"`
	NoticeAt   string `json:"notice_at"`
	ActionAt   string `json:"action_at"`
	HardStopAt string `json:"hard_stop_at"`
}

// SpotKubernetes identifies the cluster and node pool of a spot server that is a Kubernetes
// worker.
type SpotKubernetes struct {
	ClusterUUID string `json:"cluster_uuid"`
	PoolUUID    string `json:"pool_uuid"`
}

// SpotInterruption is one interruption of a spot VPS. State is one of the SpotState constants.
// CompletedAt is nil while the interruption is open.
type SpotInterruption struct {
	ID          string          `json:"id"`
	VPSID       int             `json:"vps_id"`
	VPSName     string          `json:"vps_name"`
	PlanName    string          `json:"plan_name"`
	Location    string          `json:"location"`
	ProjectID   int             `json:"project_id"`
	Kubernetes  *SpotKubernetes `json:"kubernetes"`
	Action      string          `json:"action"`
	State       string          `json:"state"`
	NoticeAt    string          `json:"notice_at"`
	ActionAt    string          `json:"action_at"`
	HardStopAt  string          `json:"hard_stop_at"`
	CompletedAt *string         `json:"completed_at"`
}

// SpotInterruptionPage is a page of interruptions, newest notice first. NextBefore is the value
// of SpotInterruptionOptions.Before for the next page, nil on the last one.
type SpotInterruptionPage struct {
	Interruptions []SpotInterruption `json:"interruptions"`
	NextBefore    *string            `json:"next_before"`
}

// SpotInterruptionOptions filters a list of interruptions. Zero values are not sent. State is
// one of notified, completed, completed_by_customer and cancelled; Since and Before are ISO 8601
// times on the notice time; Limit is 1 to 200 (the API default is 50).
type SpotInterruptionOptions struct {
	State     string
	ProjectID int
	VPSID     int
	Limit     int
	Since     string
	Before    string
}

func (o *SpotInterruptionOptions) query() string {
	v := url.Values{}
	if o.State != "" {
		v.Set("state", o.State)
	}
	if o.ProjectID > 0 {
		v.Set("project_id", strconv.Itoa(o.ProjectID))
	}
	if o.VPSID > 0 {
		v.Set("vps_id", strconv.Itoa(o.VPSID))
	}
	if o.Limit > 0 {
		v.Set("limit", strconv.Itoa(o.Limit))
	}
	if o.Since != "" {
		v.Set("since", o.Since)
	}
	if o.Before != "" {
		v.Set("before", o.Before)
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

// SpotCapacity is the answer of the capacity call: platform-wide information about which spot
// plans can be ordered and how often they were interrupted over the window.
type SpotCapacity struct {
	GeneratedAt string             `json:"generated_at"`
	WindowDays  int                `json:"window_days"`
	Plans       []SpotCapacityPlan `json:"plans"`
}

// SpotCapacityPlan is the capacity of one spot plan in one location. InterruptionBand is one of
// "<5%", "5-10%", "10-15%", "15-20%" and ">20%".
type SpotCapacityPlan struct {
	PlanName            string  `json:"plan_name"`
	Location            string  `json:"location"`
	Available           bool    `json:"available"`
	Interruptions30d    int     `json:"interruptions_30d"`
	InstanceMonths30d   float64 `json:"instance_months_30d"`
	InterruptionRate30d float64 `json:"interruption_rate_30d"`
	InterruptionBand    string  `json:"interruption_band"`
}

// SpotCapacityOptions filters the capacity call.
type SpotCapacityOptions struct {
	Location string
	PlanName string
}

// SpotEventRule subscribes a webhook destination to spot events, of the whole organization
// (ProjectID nil) or of one project. Destinations are managed with the ObjectStorage event
// destination calls. Events are the SpotEvent* constants.
type SpotEventRule struct {
	UUID            string   `json:"uuid"`
	Name            string   `json:"name"`
	DestinationUUID string   `json:"destination_uuid"`
	DestinationName string   `json:"destination_name"`
	Events          []string `json:"events"`
	ProjectID       *int     `json:"project_id"`
	Enabled         bool     `json:"enabled"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       *string  `json:"updated_at"`
}

// CreateSpotEventRuleRequest creates a rule. The destination must be active and of the
// organization. Enabled defaults to true.
type CreateSpotEventRuleRequest struct {
	Name            string   `json:"name"`
	DestinationUUID string   `json:"destination_uuid"`
	Events          []string `json:"events"`
	ProjectID       *int     `json:"project_id"`
	Enabled         *bool    `json:"enabled,omitempty"`
}

// UpdateSpotEventRuleRequest changes a rule; nil fields are left as they are. The destination
// and the project cannot change: delete the rule and create another.
type UpdateSpotEventRuleRequest struct {
	Name    *string  `json:"name,omitempty"`
	Events  []string `json:"events,omitempty"`
	Enabled *bool    `json:"enabled,omitempty"`
}

// SpotEvent is the body of a spot webhook delivery. Check the signature on the raw body with
// VerifyStorageEventSignature (same headers and signature as the Object Storage events) before
// decoding it. Deliveries are at least once and unordered: use Data.Interruption.State and
// CreatedAt, not arrival order.
type SpotEvent struct {
	ID        string             `json:"id"`
	Type      string             `json:"type"`
	CreatedAt string             `json:"created_at"`
	Data      SpotEventData      `json:"data"`
	Delivery  *SpotEventDelivery `json:"delivery,omitempty"`
}

// SpotEventData describes the server of a spot event. Interruption is nil in
// SpotEventInterruptionRisk events, which carry Risk instead.
type SpotEventData struct {
	VPSID        int                    `json:"vps_id"`
	VPSName      string                 `json:"vps_name"`
	ProjectID    int                    `json:"project_id"`
	PlanName     string                 `json:"plan_name"`
	Location     string                 `json:"location"`
	Kubernetes   *SpotKubernetes        `json:"kubernetes"`
	Interruption *SpotEventInterruption `json:"interruption,omitempty"`
	Risk         *SpotEventRisk         `json:"risk,omitempty"`
}

// SpotEventInterruption is the interruption of a spot event. State is one of the SpotState
// constants; CompletedAt is nil until the interruption ends.
type SpotEventInterruption struct {
	ID          string  `json:"id"`
	Action      string  `json:"action"`
	State       string  `json:"state"`
	NoticeAt    string  `json:"notice_at"`
	ActionAt    string  `json:"action_at"`
	HardStopAt  string  `json:"hard_stop_at"`
	CompletedAt *string `json:"completed_at"`
}

// SpotEventRisk is the risk block of a SpotEventInterruptionRisk event.
type SpotEventRisk struct {
	Level string `json:"level"`
	Since string `json:"since"`
}

// SpotEventDelivery is the delivery block added to the body: the delivery id and the attempt.
type SpotEventDelivery struct {
	ID      string `json:"id"`
	Attempt int    `json:"attempt"`
}
