package web

import (
	"github.com/XtremeOwnage/pikiosk/internal/browser"
	"github.com/XtremeOwnage/pikiosk/internal/cast"
	"github.com/XtremeOwnage/pikiosk/internal/config"
	"github.com/XtremeOwnage/pikiosk/internal/dial"
	"github.com/XtremeOwnage/pikiosk/internal/kiosk"
	"github.com/XtremeOwnage/pikiosk/internal/mqtt"
	"github.com/XtremeOwnage/pikiosk/internal/system"
	"github.com/XtremeOwnage/pikiosk/internal/update"
)

// Request and response bodies of the REST API. The API reference is built
// from these types; see apispec.go.

type okResponse struct {
	OK bool `json:"ok"`
}

type passwordRequest struct {
	Password string `json:"password"`
}

type authResponse struct {
	SetupRequired bool        `json:"setup_required"`
	Authenticated bool        `json:"authenticated"`
	DeviceName    string      `json:"device_name"`
	User          string      `json:"user,omitempty"`
	OIDC          *oidcButton `json:"oidc,omitempty"`
}

type oidcButton struct {
	Label string `json:"label"`
}

type stateResponse struct {
	State   kiosk.State   `json:"state"`
	Browser browserState  `json:"browser"`
	Player  playerStatus  `json:"player"`
	MQTT    string        `json:"mqtt"`
	Cast    cast.Status   `json:"cast"`
	Update  update.Status `json:"update"`
	YouTube *dial.Status  `json:"youtube"`
	// Device is documented as deviceStats.
	Device map[string]any `json:"device"`
}

type browserState struct {
	browser.Status
	Title string `json:"title,omitempty"`
}

type playerStatus struct {
	Playing   bool   `json:"playing"`
	URL       string `json:"url"`
	LastError string `json:"last_error"`
}

// deviceStats documents the map that Server.Stats returns.
type deviceStats struct {
	CPUTempC        float64 `json:"cpu_temp_c,omitempty"`
	BootTime        string  `json:"boot_time,omitempty"`
	IP              string  `json:"ip,omitempty"`
	Load            float64 `json:"load,omitempty"`
	BrowserRestarts int     `json:"browser_restarts"`
	Version         string  `json:"version"`
}

type toastResponse struct {
	ID string `json:"id"`
}

type inputRequest struct {
	Type string  `json:"type"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	DY   float64 `json:"dy"`
	Text string  `json:"text"`
	Key  string  `json:"key"`
}

type generalRequest struct {
	DeviceName  string `json:"device_name"`
	DeviceID    string `json:"device_id"`
	DefaultView string `json:"default_view"`
}

type viewsRequest struct {
	Views       []config.View     `json:"views"`
	DefaultView string            `json:"default_view"`
	Renames     map[string]string `json:"renames,omitempty"`
}

type rotationsRequest struct {
	Rotations       []config.Rotation `json:"rotations"`
	DefaultRotation string            `json:"default_rotation"`
}

type pipsRequest struct {
	PiPs []config.PiP `json:"pips"`
}

type topicResponse struct {
	Topic string `json:"topic"`
}

type topicsResponse struct {
	Topics []string `json:"topics"`
}

type codeResponse struct {
	Code string `json:"code"`
}

type changePasswordRequest struct {
	Current string `json:"current"`
	New     string `json:"new"`
}

type tokenResponse struct {
	APIToken string `json:"api_token"`
}

type wifiConnectRequest struct {
	SSID     string `json:"ssid"`
	Password string `json:"password"`
}

type onRequest struct {
	On bool `json:"on"`
}

type nameRequest struct {
	Name string `json:"name"`
}

type idRequest struct {
	ID string `json:"id"`
}

type timezoneRequest struct {
	Timezone string `json:"timezone"`
}

type systemResponse struct {
	Info     system.Info `json:"info"`
	APIToken string      `json:"api_token"`
}

type restoreRequest struct {
	Backup   Backup   `json:"backup"`
	Sections []string `json:"sections"`
}

type restoreResponse struct {
	OK       bool     `json:"ok"`
	Sections []string `json:"sections"`
	Sounds   int      `json:"sounds"`
}

// toastRequest is a toast command that also takes the payload of an Apprise
// json:// notification.
type toastRequest struct {
	mqtt.Command
	Type        string `json:"type,omitempty"`
	Version     string `json:"version,omitempty"`
	Attachments []any  `json:"attachments,omitempty"`
}

var appriseLevels = map[string]string{"info": "info", "success": "success", "warning": "warning", "failure": "error"}
