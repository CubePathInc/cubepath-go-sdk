package cubepath

import (
	"context"
	"net/url"
)

// SpotService handles the organization-wide calls of the spot instances. The spot block of one
// server is read with VPS.Spot and VPS.SpotInterruptions. Get it with Client.Spot.
type SpotService interface {
	// ListInterruptions lists the interruptions of the organization, newest notice first.
	ListInterruptions(ctx context.Context, opts *SpotInterruptionOptions) (*SpotInterruptionPage, error)
	// Capacity returns the availability and the 30-day interruption rate of the spot plans.
	// opts may be nil.
	Capacity(ctx context.Context, opts *SpotCapacityOptions) (*SpotCapacity, error)
	ListEventRules(ctx context.Context) ([]SpotEventRule, error)
	CreateEventRule(ctx context.Context, req *CreateSpotEventRuleRequest) (*SpotEventRule, error)
	UpdateEventRule(ctx context.Context, ruleUUID string, req *UpdateSpotEventRuleRequest) (*SpotEventRule, error)
	DeleteEventRule(ctx context.Context, ruleUUID string) error
}

type spotService struct {
	client *Client
}

func (s *spotService) ListInterruptions(ctx context.Context, opts *SpotInterruptionOptions) (*SpotInterruptionPage, error) {
	path := "/spot/interruptions"
	if opts != nil {
		path += opts.query()
	}
	var out SpotInterruptionPage
	if err := s.client.get(ctx, path, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *spotService) Capacity(ctx context.Context, opts *SpotCapacityOptions) (*SpotCapacity, error) {
	path := "/spot/capacity"
	if opts != nil {
		v := url.Values{}
		if opts.Location != "" {
			v.Set("location", opts.Location)
		}
		if opts.PlanName != "" {
			v.Set("plan_name", opts.PlanName)
		}
		if len(v) > 0 {
			path += "?" + v.Encode()
		}
	}
	var out SpotCapacity
	if err := s.client.get(ctx, path, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *spotService) ListEventRules(ctx context.Context) ([]SpotEventRule, error) {
	var out []SpotEventRule
	if err := s.client.get(ctx, "/spot/event-rules", &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *spotService) CreateEventRule(ctx context.Context, req *CreateSpotEventRuleRequest) (*SpotEventRule, error) {
	var out SpotEventRule
	if err := s.client.post(ctx, "/spot/event-rules", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *spotService) UpdateEventRule(ctx context.Context, ruleUUID string, req *UpdateSpotEventRuleRequest) (*SpotEventRule, error) {
	var out SpotEventRule
	if err := s.client.put(ctx, "/spot/event-rules/"+url.PathEscape(ruleUUID), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *spotService) DeleteEventRule(ctx context.Context, ruleUUID string) error {
	return s.client.del(ctx, "/spot/event-rules/"+url.PathEscape(ruleUUID))
}
