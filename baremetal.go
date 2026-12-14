package cubepath

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// BaremetalService handles communication with the baremetal related methods of the CubePath API.
//
// Every method that takes baremetalID takes the server uuid (Baremetal.ID), in any case.
// Anything else, a number included, is rejected before a request is made. The fields that name
// a baremetal server in other resources (route NextHopTarget, BGP PeerTarget, load balancer
// TargetUUID, alert TargetID) take the uuid too.
type BaremetalService interface {
	Deploy(ctx context.Context, projectID int, req *CreateBaremetalRequest) (*TaskResponse, error)
	List(ctx context.Context) ([]ProjectResponse, error)
	// Get finds the server in the project listing by uuid. When it is not there it returns an
	// *APIError with status 404 (see IsNotFound).
	Get(ctx context.Context, baremetalID string) (*Baremetal, error)
	Update(ctx context.Context, baremetalID string, req *UpdateBaremetalRequest) error
	Power(ctx context.Context, baremetalID string, action string) error
	Rescue(ctx context.Context, baremetalID string) (*RescueResponse, error)
	ResetBMC(ctx context.Context, baremetalID string) error
	BMCSensors(ctx context.Context, baremetalID string) (*BMCSensors, error)
	IPMISession(ctx context.Context, baremetalID string) (*IPMISession, error)
	Reinstall(ctx context.Context, baremetalID string, req *ReinstallBaremetalRequest) error
	ReinstallStatus(ctx context.Context, baremetalID string) (*ReinstallStatus, error)
	CancelReinstall(ctx context.Context, baremetalID string) error
	MonitoringEnable(ctx context.Context, baremetalID string) error
	MonitoringDisable(ctx context.Context, baremetalID string) error
	// ListModels returns the server models for sale per location, with their stock.
	ListModels(ctx context.Context) ([]BaremetalModelLocation, error)
	// ListOS returns the operating systems a server can be reinstalled with, each with the
	// disk layouts compatible with its hardware.
	ListOS(ctx context.Context, baremetalID string) ([]BaremetalOS, error)
	// SetProtection enables or disables destruction protection.
	SetProtection(ctx context.Context, baremetalID string, enabled bool) error
	MoveToProject(ctx context.Context, baremetalID string, projectID int) error
	// AddSSHKeys associates SSH keys with the server; they are installed on the next reinstall.
	AddSSHKeys(ctx context.Context, baremetalID string, sshKeyIDs []int) error
	RemoveSSHKey(ctx context.Context, baremetalID string, sshKeyID int) error
	// AttachNetwork attaches the server to a private network of the same location; restart
	// it to apply the change.
	AttachNetwork(ctx context.Context, baremetalID string, networkID int) error
	// DetachNetwork detaches the server from its private network; restart it to apply.
	DetachNetwork(ctx context.Context, baremetalID string) error
}

// Baremetal represents a baremetal server.
type Baremetal struct {
	// ID is the server uuid, the reference every Baremetal method takes.
	ID string `json:"id"`
	// UUID carries the same uuid as ID.
	UUID             string         `json:"uuid"`
	Hostname         string         `json:"hostname"`
	Label            string         `json:"label"`
	ProjectID        int            `json:"project_id"`
	Status           string         `json:"status"`
	User             string         `json:"user"`
	OS               *OSInfo        `json:"os"`
	Location         Location       `json:"location"`
	BaremetalModel   BaremetalModel `json:"baremetal_model"`
	FloatingIPs      []FloatingIP   `json:"floating_ips"`
	MonitoringEnable bool           `json:"monitoring_enable"`
	SSHUsername      string         `json:"ssh_username"`
	SSHKey           *SSHKeyRef     `json:"ssh_key,omitempty"`
	Protected        bool           `json:"protected"`
	CreatedAt        time.Time      `json:"created_at"`
}

// SSHKeyRef represents a reference to an SSH key.
type SSHKeyRef struct {
	Name string `json:"name"`
}

// BaremetalModel represents a baremetal server model.
type BaremetalModel struct {
	ID          int     `json:"id"`
	ModelName   string  `json:"model_name"`
	CPU         string  `json:"cpu"`
	CPUSpecs    string  `json:"cpu_specs"`
	CPUBench    float64 `json:"cpu_bench"`
	RAM         int     `json:"ram"`
	RAMSize     int     `json:"ram_size"`
	RAMType     string  `json:"ram_type"`
	StorageType string  `json:"storage_type"`
	DiskCount   int     `json:"disk_count"`
	DiskSize    string  `json:"disk_size"`
	DiskType    string  `json:"disk_type"`
	Port        int     `json:"port"`
	KVM         string  `json:"kvm"`
	Price       float64 `json:"price"`
}

// OSInfo represents operating system information.
type OSInfo struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// CreateBaremetalRequest represents a request to deploy a baremetal server.
type CreateBaremetalRequest struct {
	ModelName      string `json:"model_name"`
	LocationName   string `json:"location_name"`
	Hostname       string `json:"hostname"`
	Label          string `json:"label,omitempty"`
	User           string `json:"user,omitempty"`
	Password       string `json:"password"`
	SSHKeyIDs      []int  `json:"ssh_key_ids,omitempty"`
	OSName         string `json:"os_name,omitempty"`
	DiskLayoutName string `json:"disk_layout_name,omitempty"`
	// BillingPeriod is the period paid up front and renewed at the same period: monthly
	// (default), quarterly, semiannually or yearly. A period is sold only when the model has a
	// BaremetalPrice row for it.
	BillingPeriod string `json:"billing_period,omitempty"`
	// PaymentMethod is "card" (default, charged now) or "bank_transfer" (BaremetalPaymentBankTransfer):
	// nothing is charged, an unpaid invoice due in 3 days is created and the server is delivered
	// once the transfer is received. The answer then carries Status "awaiting_payment" and the
	// invoice fields of TaskResponse.
	PaymentMethod string `json:"payment_method,omitempty"`
	// IdempotencyKey is sent as the Idempotency-Key header (it is not part of the body). It is
	// mandatory for bank transfer: when empty, a random UUID is generated for the call. A retry
	// with the same key returns the same order. Card orders send the header only when it is set.
	IdempotencyKey string `json:"-"`
}

// Billing periods and payment methods of CreateBaremetalRequest.
const (
	BaremetalPeriodMonthly      = "monthly"
	BaremetalPeriodQuarterly    = "quarterly"
	BaremetalPeriodSemiannually = "semiannually"
	BaremetalPeriodYearly       = "yearly"

	BaremetalPaymentCard         = "card"
	BaremetalPaymentBankTransfer = "bank_transfer"
)

// UpdateBaremetalRequest represents a request to update a baremetal server.
type UpdateBaremetalRequest struct {
	Hostname *string `json:"hostname,omitempty"`
	Label    *string `json:"label,omitempty"`
	Tags     *string `json:"tags,omitempty"`
}

// ReinstallBaremetalRequest represents a request to reinstall a baremetal OS.
type ReinstallBaremetalRequest struct {
	OSName         string `json:"os_name"`
	DiskLayoutName string `json:"disk_layout_name,omitempty"`
	User           string `json:"user,omitempty"`
	Password       string `json:"password"`
	Hostname       string `json:"hostname,omitempty"`
	SSHKeyIDs      []int  `json:"ssh_key_ids,omitempty"`
}

// RescueResponse represents the response from activating rescue mode.
type RescueResponse struct {
	Detail   string `json:"detail"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// BMCSensors represents BMC sensor data.
type BMCSensors struct {
	// Deprecated: no longer returned by the API; always empty.
	Node string `json:"node"`
	// IPMIAvailable and PowerOn are false when the BMC has not been polled recently
	// (see LastSeen).
	IPMIAvailable bool `json:"ipmi_available"`
	PowerOn       bool `json:"power_on"`
	// LastSeen is the Unix time of the last BMC poll, 0 when never polled.
	LastSeen int64 `json:"last_seen"`
	Sensors  struct {
		Temperatures []SensorReading `json:"temperatures"`
		Fans         []SensorReading `json:"fans"`
	} `json:"sensors"`
}

// SensorReading represents a single sensor reading.
type SensorReading struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
	// Unit is CELSIUS for temperatures and RPM for fans.
	Unit string `json:"unit"`
}

// IPMISession is a console session (IPMI or KVM) with a temporary username and password.
type IPMISession struct {
	ProxyURL    string `json:"proxy_url"`
	Credentials struct {
		Username string `json:"username"`
		Password string `json:"password"`
	} `json:"credentials"`
}

// ReinstallStatus represents the status of a baremetal reinstallation.
type ReinstallStatus struct {
	IsReinstalling bool   `json:"is_reinstalling"`
	Status         string `json:"status"`
	// Deprecated: no longer available; always empty.
	OSName string `json:"os_name"`
}

// BaremetalModelLocation represents the models for sale at a location.
type BaremetalModelLocation struct {
	LocationName string                `json:"location_name"`
	Description  string                `json:"description"`
	Models       []BaremetalModelOffer `json:"models"`
}

// BaremetalPrice is the price of a model for one billing period. Price is the USD total of the
// whole period, MonthlyEquivalent that total per month and DiscountPercent the saving against
// paying monthly (0 for monthly).
type BaremetalPrice struct {
	// Period is monthly, quarterly, semiannually or yearly.
	Period            string  `json:"period"`
	Months            int     `json:"months"`
	Price             float64 `json:"price"`
	SetupFee          float64 `json:"setup_fee"`
	MonthlyEquivalent float64 `json:"monthly_equivalent"`
	DiscountPercent   float64 `json:"discount_percent"`
}

// BaremetalModelOffer is a server model for sale. Price and Setup are the monthly row of
// Prices; Port is in Gbps.
type BaremetalModelOffer struct {
	ModelName string  `json:"model_name"`
	Price     float64 `json:"price"`
	// Prices has one row per billing period the model is sold with; a period without a row
	// is not sold.
	Prices []BaremetalPrice `json:"prices,omitempty"`
	// Deprecated: always 0; do not compute a discounted price from it, use Prices.
	DiscountValue float64 `json:"discount_value"`
	// Deprecated: always "fixed"; use Prices.
	DiscountType   string   `json:"discount_type"`
	CPU            string   `json:"cpu"`
	CPUSpecs       string   `json:"cpu_specs"`
	CPUBench       *float64 `json:"cpu_bench"`
	RAMSize        int      `json:"ram_size"`
	RAMType        string   `json:"ram_type"`
	DiskSize       string   `json:"disk_size"`
	DiskType       string   `json:"disk_type"`
	Port           int      `json:"port"`
	Setup          float64  `json:"setup"`
	KVM            string   `json:"kvm"`
	StockAvailable int      `json:"stock_available"`
}

// BaremetalDiskLayout is a disk layout usable when installing an operating system.
type BaremetalDiskLayout struct {
	ID             int    `json:"id"`
	Name           string `json:"name"`
	DiskLayoutName string `json:"disk_layout_name"`
	DiskType       string `json:"disk_type"`
	RAIDType       string `json:"raid_type"`
	DiskCount      int    `json:"disk_count"`
}

// BaremetalOS is an operating system with its compatible disk layouts. OSName is the value to
// pass as ReinstallBaremetalRequest.OSName.
type BaremetalOS struct {
	ID              int                   `json:"id"`
	OSName          string                `json:"os_name"`
	OperatingSystem string                `json:"operating_system"`
	DiskLayouts     []BaremetalDiskLayout `json:"disk_layouts"`
}

type baremetalService struct {
	client *Client
}

// Deploy orders a server. With PaymentMethod "bank_transfer" the Idempotency-Key header is sent
// (req.IdempotencyKey, or a generated UUID) and the answer is an unpaid invoice: see
// TaskResponse.Status "awaiting_payment" and its invoice fields.
func (s *baremetalService) Deploy(ctx context.Context, projectID int, req *CreateBaremetalRequest) (*TaskResponse, error) {
	var result TaskResponse
	key := ""
	if req != nil {
		key = req.IdempotencyKey
		if key == "" && req.PaymentMethod == BaremetalPaymentBankTransfer {
			var err error
			if key, err = newIdempotencyKey(); err != nil {
				return nil, err
			}
		}
	}
	if key != "" {
		ctx = withHeader(ctx, "Idempotency-Key", key)
	}
	if err := s.client.post(ctx, fmt.Sprintf("/baremetal/deploy/%d", projectID), req, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *baremetalService) List(ctx context.Context) ([]ProjectResponse, error) {
	var projects []ProjectResponse
	if err := s.client.get(ctx, "/projects/", &projects); err != nil {
		return nil, err
	}
	return projects, nil
}

func (s *baremetalService) Get(ctx context.Context, baremetalID string) (*Baremetal, error) {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return nil, err
	}
	projects, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		for i := range p.Baremetals {
			if strings.EqualFold(p.Baremetals[i].ID, baremetalID) {
				return &p.Baremetals[i], nil
			}
		}
	}
	return nil, &APIError{StatusCode: 404, Message: "Not Found", Detail: fmt.Sprintf("baremetal server %s not found", baremetalID)}
}

func (s *baremetalService) Update(ctx context.Context, baremetalID string, req *UpdateBaremetalRequest) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	return s.client.patch(ctx, fmt.Sprintf("/baremetal/update/%s", baremetalID), req, nil)
}

func (s *baremetalService) Power(ctx context.Context, baremetalID string, action string) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	return s.client.post(ctx, fmt.Sprintf("/baremetal/%s/power/%s", baremetalID, action), nil, nil)
}

func (s *baremetalService) Rescue(ctx context.Context, baremetalID string) (*RescueResponse, error) {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return nil, err
	}
	var result RescueResponse
	if err := s.client.post(ctx, fmt.Sprintf("/baremetal/%s/rescue", baremetalID), nil, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *baremetalService) ResetBMC(ctx context.Context, baremetalID string) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	return s.client.post(ctx, fmt.Sprintf("/baremetal/%s/reset-bmc", baremetalID), nil, nil)
}

// BMCSensors returns the temperatures and fan speeds the BMC reported on its last poll.
// Sensors are served through GraphQL; the old REST /bmc-sensors endpoint no longer exists.
func (s *baremetalService) BMCSensors(ctx context.Context, baremetalID string) (*BMCSensors, error) {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return nil, err
	}
	type sensor struct {
		Name  string  `json:"name"`
		Value float64 `json:"value"`
		Unit  string  `json:"unit"`
	}
	var data struct {
		Baremetal *struct {
			Sensors struct {
				IPMIAvailable *bool    `json:"ipmiAvailable"`
				PowerOn       *bool    `json:"powerOn"`
				LastSeen      *int64   `json:"lastSeen"`
				Temperatures  []sensor `json:"temperatures"`
				Fans          []sensor `json:"fans"`
			} `json:"sensors"`
		} `json:"baremetal"`
	}
	query := `query($id: ID!) { baremetal(id: $id) { sensors { ipmiAvailable powerOn lastSeen temperatures { name value unit } fans { name value unit } } } }`
	if err := s.client.graphQL(ctx, query, map[string]interface{}{"id": baremetalID}, &data); err != nil {
		return nil, err
	}
	if data.Baremetal == nil {
		return nil, &APIError{StatusCode: 404, Message: "Not Found", Detail: "Baremetal not found"}
	}
	in := data.Baremetal.Sensors
	result := &BMCSensors{}
	if in.IPMIAvailable != nil {
		result.IPMIAvailable = *in.IPMIAvailable
	}
	if in.PowerOn != nil {
		result.PowerOn = *in.PowerOn
	}
	if in.LastSeen != nil {
		result.LastSeen = *in.LastSeen
	}
	result.Sensors.Temperatures = make([]SensorReading, 0, len(in.Temperatures))
	for _, t := range in.Temperatures {
		result.Sensors.Temperatures = append(result.Sensors.Temperatures, SensorReading(t))
	}
	result.Sensors.Fans = make([]SensorReading, 0, len(in.Fans))
	for _, f := range in.Fans {
		result.Sensors.Fans = append(result.Sensors.Fans, SensorReading(f))
	}
	return result, nil
}

func (s *baremetalService) IPMISession(ctx context.Context, baremetalID string) (*IPMISession, error) {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return nil, err
	}
	var result IPMISession
	if err := s.client.post(ctx, fmt.Sprintf("/ipmi-proxy/create-session/%s", baremetalID), nil, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *baremetalService) Reinstall(ctx context.Context, baremetalID string, req *ReinstallBaremetalRequest) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	return s.client.post(ctx, fmt.Sprintf("/baremetal/%s/reinstall", baremetalID), req, nil)
}

// ReinstallStatus reports whether an OS reinstallation is running. The API no longer has a
// dedicated status endpoint: a server is reinstalling while its status is "deploying".
func (s *baremetalService) ReinstallStatus(ctx context.Context, baremetalID string) (*ReinstallStatus, error) {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return nil, err
	}
	bm, err := s.Get(ctx, baremetalID)
	if err != nil {
		return nil, err
	}
	return &ReinstallStatus{IsReinstalling: bm.Status == "deploying", Status: bm.Status}, nil
}

// CancelReinstall cancels a pending or running OS reinstallation.
func (s *baremetalService) CancelReinstall(ctx context.Context, baremetalID string) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	return s.client.del(ctx, fmt.Sprintf("/baremetal/%s/reinstall", baremetalID))
}

func (s *baremetalService) MonitoringEnable(ctx context.Context, baremetalID string) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	return s.client.put(ctx, fmt.Sprintf("/baremetal/%s/monitoring?enable=true", baremetalID), nil, nil)
}

func (s *baremetalService) MonitoringDisable(ctx context.Context, baremetalID string) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	return s.client.put(ctx, fmt.Sprintf("/baremetal/%s/monitoring?enable=false", baremetalID), nil, nil)
}

func (s *baremetalService) ListModels(ctx context.Context) ([]BaremetalModelLocation, error) {
	var result struct {
		Locations []BaremetalModelLocation `json:"locations"`
	}
	if err := s.client.get(ctx, "/baremetal/models", &result); err != nil {
		return nil, err
	}
	return result.Locations, nil
}

func (s *baremetalService) ListOS(ctx context.Context, baremetalID string) ([]BaremetalOS, error) {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return nil, err
	}
	var systems []BaremetalOS
	if err := s.client.get(ctx, fmt.Sprintf("/baremetal/os/%s", baremetalID), &systems); err != nil {
		return nil, err
	}
	return systems, nil
}

func (s *baremetalService) SetProtection(ctx context.Context, baremetalID string, enabled bool) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	body := map[string]interface{}{
		"enabled": enabled,
	}
	return s.client.post(ctx, fmt.Sprintf("/baremetal/%s/protection", baremetalID), body, nil)
}

func (s *baremetalService) MoveToProject(ctx context.Context, baremetalID string, projectID int) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	body := map[string]interface{}{
		"project_id": projectID,
	}
	return s.client.post(ctx, fmt.Sprintf("/baremetal/%s/move-project", baremetalID), body, nil)
}

func (s *baremetalService) AddSSHKeys(ctx context.Context, baremetalID string, sshKeyIDs []int) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	if len(sshKeyIDs) == 0 {
		return fmt.Errorf("at least one SSH key id is required")
	}
	return s.client.post(ctx, fmt.Sprintf("/baremetal/%s/ssh-keys", baremetalID), sshKeyIDs, nil)
}

func (s *baremetalService) RemoveSSHKey(ctx context.Context, baremetalID string, sshKeyID int) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	return s.client.del(ctx, fmt.Sprintf("/baremetal/%s/ssh-keys/%d", baremetalID, sshKeyID))
}

func (s *baremetalService) AttachNetwork(ctx context.Context, baremetalID string, networkID int) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	body := map[string]interface{}{
		"network_id": networkID,
	}
	return s.client.post(ctx, fmt.Sprintf("/baremetal/%s/network", baremetalID), body, nil)
}

func (s *baremetalService) DetachNetwork(ctx context.Context, baremetalID string) error {
	baremetalID, err := baremetalRef(baremetalID)
	if err != nil {
		return err
	}
	return s.client.del(ctx, fmt.Sprintf("/baremetal/%s/network", baremetalID))
}
