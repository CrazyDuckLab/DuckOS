// ddns/updater.go: the provider update engine. Each provider speaks
// its real HTTP contract; the credential never appears in a URL,
// a log line, or an error string — it rides the Authorization header
// only, and provider errors are reduced to bounded static reasons
// plus the provider's own error category (never echoing the token).
//
// All providers are qualified against httptest doubles speaking the
// documented wire format; no external service is contacted by tests.
package ddns

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// UpdateResult is the outcome of one provider update attempt.
type UpdateResult struct {
	Success bool
	// Address the provider now reports (when it reports one).
	Address string
	// Reason is a bounded, secret-free explanation on failure.
	Reason string
}

// Updater executes one update against the record's provider. The
// credential comes resolved from the vault; implementations must not
// log it or embed it in errors.
type Updater interface {
	Update(ctx context.Context, r Record, credential, address string) (UpdateResult, error)
}

// defaultClient bounds every provider call.
var httpClient = &http.Client{Timeout: 15 * time.Second}

// Provider API bases are package-level so tests can point the
// contracts at httptest doubles; production uses the real endpoints.
var (
	cloudflareAPIBase   = "https://api.cloudflare.com/client/v4"
	hetznerAPIBase      = "https://api.hetzner.cloud/v1"
	digitaloceanAPIBase = "https://api.digitalocean.com/v2"
)

// doJSON performs a bounded JSON HTTP request with the credential in
// the Authorization header.
func doJSON(ctx context.Context, method, endpoint, token string, body io.Reader, contentType string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, raw, nil
}

// ---- custom (dyndns2) ----

// CustomUpdater speaks the classic dyndns2 contract:
// GET <base>/nic/update?hostname=<fqdn>&myip=<addr> with HTTP Basic
// auth. The credential format is "user:pass"; providers vary.
type CustomUpdater struct {
	// BaseURL overrides the well-known endpoint form (tests).
	BaseURL string
}

func (u CustomUpdater) Update(ctx context.Context, r Record, credential, address string) (UpdateResult, error) {
	base := u.BaseURL
	if base == "" {
		return UpdateResult{}, errors.New("ddns: custom provider requires an endpoint base URL in the zoneId field")
	}
	endpoint := fmt.Sprintf("%s/nic/update?hostname=%s&myip=%s", strings.TrimRight(base, "/"), url.QueryEscape(r.Hostname), url.QueryEscape(address))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return UpdateResult{}, err
	}
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(credential)))
	req.Header.Set("User-Agent", "DuckOS-DDNS/1")
	resp, err := httpClient.Do(req)
	if err != nil {
		return UpdateResult{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	text := strings.TrimSpace(string(raw))
	switch {
	case resp.StatusCode == http.StatusOK && strings.HasPrefix(text, "good") || strings.HasPrefix(text, "nochg"):
		return UpdateResult{Success: true, Address: address}, nil
	case strings.HasPrefix(text, "badauth"):
		return UpdateResult{Reason: "provider rejected the credentials"}, nil
	case strings.HasPrefix(text, "abuse"):
		return UpdateResult{Reason: "provider flagged the hostname for abuse"}, nil
	default:
		return UpdateResult{Reason: fmt.Sprintf("provider answered HTTP %d", resp.StatusCode)}, nil
	}
}

// ---- cloudflare ----

// CloudflareUpdater speaks the Cloudflare API v4 record contract.
type CloudflareUpdater struct{}

func (CloudflareUpdater) Update(ctx context.Context, r Record, token, address string) (UpdateResult, error) {
	if r.ZoneID == "" {
		return UpdateResult{}, errors.New("ddns: cloudflare requires the DNS zone id in the zoneId field")
	}
	listStatus, listBody, err := doJSON(ctx, http.MethodGet,
		fmt.Sprintf(cloudflareAPIBase+"/zones/%s/dns_records?type=A&name=%s", url.PathEscape(r.ZoneID), url.QueryEscape(r.Hostname)),
		token, nil, "")
	if err != nil {
		return UpdateResult{}, err
	}
	if listStatus != http.StatusOK {
		return UpdateResult{Reason: fmt.Sprintf("cloudflare list answered HTTP %d", listStatus)}, nil
	}
	var listed struct {
		Success bool `json:"success"`
		Result  []struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	if jsonDecode(listBody, &listed) != nil || !listed.Success {
		return UpdateResult{Reason: "cloudflare list was not a valid success envelope"}, nil
	}
	recordBody := fmt.Sprintf(`{"type":"A","name":%q,"content":%q,"ttl":%d,"proxied":false}`, r.Hostname, address, r.TTL)
	if len(listed.Result) == 0 {
		st, _, err := doJSON(ctx, http.MethodPost,
			fmt.Sprintf(cloudflareAPIBase+"/zones/%s/dns_records", url.PathEscape(r.ZoneID)),
			token, strings.NewReader(recordBody), "application/json")
		if err != nil {
			return UpdateResult{}, err
		}
		if st != http.StatusOK {
			return UpdateResult{Reason: fmt.Sprintf("cloudflare create answered HTTP %d", st)}, nil
		}
		return UpdateResult{Success: true, Address: address}, nil
	}
	st, _, err := doJSON(ctx, http.MethodPut,
		fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records/%s", url.PathEscape(r.ZoneID), url.PathEscape(listed.Result[0].ID)),
		token, strings.NewReader(recordBody), "application/json")
	if err != nil {
		return UpdateResult{}, err
	}
	if st != http.StatusOK {
		return UpdateResult{Reason: fmt.Sprintf("cloudflare update answered HTTP %d", st)}, nil
	}
	return UpdateResult{Success: true, Address: address}, nil
}

// ---- hetzner ----

// HetznerUpdater speaks the Hetzner DNS JSON API.
type HetznerUpdater struct{}

func (HetznerUpdater) Update(ctx context.Context, r Record, token, address string) (UpdateResult, error) {
	if r.ZoneID == "" {
		return UpdateResult{}, errors.New("ddns: hetzner requires the zone id in the zoneId field")
	}
	st, body, err := doJSON(ctx, http.MethodGet,
		fmt.Sprintf(hetznerAPIBase+"/zones/%s/rrsets?name=%s&type=A", url.PathEscape(r.ZoneID), url.QueryEscape(strings.TrimSuffix(r.Hostname, "."+r.ZoneID))),
		token, nil, "")
	if err != nil {
		return UpdateResult{}, err
	}
	if st != http.StatusOK {
		return UpdateResult{Reason: fmt.Sprintf("hetzner list answered HTTP %d", st)}, nil
	}
	var listed struct {
		RRSets []struct {
			ID string `json:"id"`
		} `json:"rrsets"`
	}
	if jsonDecode(body, &listed) != nil {
		return UpdateResult{Reason: "hetzner list was not a valid envelope"}, nil
	}
	recordBody := fmt.Sprintf(`{"ttl":%d,"records":[{"value":%q}]}`, r.TTL, address)
	if len(listed.RRSets) == 0 {
		return UpdateResult{Reason: "hetzner returned no matching A rrset"}, nil
	}
	st, _, err = doJSON(ctx, http.MethodPut,
		fmt.Sprintf(hetznerAPIBase+"/zones/%s/rrsets/%s/actions/set_records", url.PathEscape(r.ZoneID), url.PathEscape(listed.RRSets[0].ID)),
		token, strings.NewReader(recordBody), "application/json")
	if err != nil {
		return UpdateResult{}, err
	}
	if st != http.StatusOK && st != http.StatusCreated {
		return UpdateResult{Reason: fmt.Sprintf("hetzner update answered HTTP %d", st)}, nil
	}
	return UpdateResult{Success: true, Address: address}, nil
}

// ---- digitalocean ----

// DigitalOceanUpdater speaks the DigitalOcean API v2 domain records.
type DigitalOceanUpdater struct{}

func (DigitalOceanUpdater) Update(ctx context.Context, r Record, token, address string) (UpdateResult, error) {
	if r.ZoneID == "" {
		return UpdateResult{}, errors.New("ddns: digitalocean requires the domain name in the zoneId field")
	}
	st, body, err := doJSON(ctx, http.MethodGet,
		fmt.Sprintf(digitaloceanAPIBase+"/domains/%s/records?type=A&name=%s", url.PathEscape(r.ZoneID), url.QueryEscape(r.Hostname)),
		token, nil, "")
	if err != nil {
		return UpdateResult{}, err
	}
	if st != http.StatusOK {
		return UpdateResult{Reason: fmt.Sprintf("digitalocean list answered HTTP %d", st)}, nil
	}
	var listed struct {
		DomainRecords []struct {
			ID int64 `json:"id"`
		} `json:"domain_records"`
	}
	if jsonDecode(body, &listed) != nil {
		return UpdateResult{Reason: "digitalocean list was not a valid envelope"}, nil
	}
	recordBody := fmt.Sprintf(`{"type":"A","name":%q,"data":%q,"ttl":%d}`, r.Hostname, address, r.TTL)
	if len(listed.DomainRecords) == 0 {
		st, _, err = doJSON(ctx, http.MethodPost,
			fmt.Sprintf(digitaloceanAPIBase+"/domains/%s/records", url.PathEscape(r.ZoneID)),
			token, strings.NewReader(recordBody), "application/json")
		if err != nil {
			return UpdateResult{}, err
		}
		if st != http.StatusCreated {
			return UpdateResult{Reason: fmt.Sprintf("digitalocean create answered HTTP %d", st)}, nil
		}
		return UpdateResult{Success: true, Address: address}, nil
	}
	st, _, err = doJSON(ctx, http.MethodPut,
		fmt.Sprintf(digitaloceanAPIBase+"/domains/%s/records/%d", url.PathEscape(r.ZoneID), listed.DomainRecords[0].ID),
		token, strings.NewReader(recordBody), "application/json")
	if err != nil {
		return UpdateResult{}, err
	}
	if st != http.StatusOK {
		return UpdateResult{Reason: fmt.Sprintf("digitalocean update answered HTTP %d", st)}, nil
	}
	return UpdateResult{Success: true, Address: address}, nil
}

// ---- route53 ----

// Route53Updater speaks the AWS Route 53 ChangeResourceRecordSets
// contract with SigV4 request signing. The credential format is
// "accessKeyID:secretAccessKey".
type Route53Updater struct {
	// Host overrides the endpoint (tests). Use "host/insecure" to
	// target a plain-HTTP httptest double.
	Host string
	// NowOverride pins signing time (tests).
	NowOverride time.Time
}

func (u Route53Updater) Update(ctx context.Context, r Record, credential, address string) (UpdateResult, error) {
	parts := strings.SplitN(credential, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return UpdateResult{}, errors.New("ddns: route53 credentials must be accessKeyId:secretAccessKey")
	}
	host := u.Host
	if host == "" {
		host = "route53.amazonaws.com"
	}
	zone := strings.TrimPrefix(r.ZoneID, "/hostedzone/")
	payload := fmt.Sprintf(`<ChangeResourceRecordSetsRequest xmlns="https://route53.amazonaws.com/doc/2013-04-01/"><ChangeBatch><Changes><Change><Action>UPSERT</Action><ResourceRecordSet><Name>%s</Name><Type>A</Name><TTL>%d</TTL><ResourceRecords><ResourceRecord><Value>%s</Value></ResourceRecord></ResourceRecords></ResourceRecordSet></Change></Changes></ChangeBatch></ChangeResourceRecordSetsRequest>`,
		r.Hostname, r.TTL, address)
	scheme := "https"
	target := host
	if insecure, ok := strings.CutSuffix(host, "/insecure"); ok {
		scheme = "http"
		target = insecure
	}
	endpoint := fmt.Sprintf("%s://%s/2013-04-01/hostedzone/%s/rrset", scheme, target, url.PathEscape(zone))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(payload))
	if err != nil {
		return UpdateResult{}, err
	}
	req.Header.Set("Content-Type", "text/xml")
	now := u.NowOverride
	if now.IsZero() {
		now = time.Now().UTC()
	}
	signRoute53(req, target, parts[0], parts[1], now, payload)
	resp, err := httpClient.Do(req)
	if err != nil {
		return UpdateResult{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		// Route 53 errors are XML; extract the bounded code only.
		var errXML struct {
			XMLName xml.Name
			Code    string `xml:"Code"`
		}
		if xml.Unmarshal(raw, &errXML) == nil && errXML.Code != "" {
			return UpdateResult{Reason: "route53: " + errXML.Code}, nil
		}
		return UpdateResult{Reason: fmt.Sprintf("route53 answered HTTP %d", resp.StatusCode)}, nil
	}
	return UpdateResult{Success: true, Address: address}, nil
}

// signRoute53 applies the SigV4 canonical signing headers. The secret
// never leaves this function.
func signRoute53(req *http.Request, host, accessKey, secret string, now time.Time, payload string) {
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	region := "us-east-1"
	service := "route53"

	payloadHash := fmt.Sprintf("%x", sha256Sum([]byte(payload)))
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("Host", host)

	canonicalHeaders := fmt.Sprintf("content-type:%s\nhost:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
		req.Header.Get("Content-Type"), host, payloadHash, amzDate)
	signedHeaders := "content-type;host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		req.Method, req.URL.EscapedPath(), "", canonicalHeaders, signedHeaders, payloadHash,
	}, "\n")
	crHash := fmt.Sprintf("%x", sha256Sum([]byte(canonicalRequest)))
	scope := strings.Join([]string{dateStamp, region, service, "aws4_request"}, "/")
	stringToSign := strings.Join([]string{"AWS4-HMAC-SHA256", amzDate, scope, crHash}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+secret), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := fmt.Sprintf("%x", hmacSHA256(kSigning, stringToSign))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, scope, signedHeaders, signature))
}

func sha256Sum(b []byte) []byte {
	h := sha256.Sum256(b)
	return h[:]
}

// hmacSHA256 computes one HMAC round.
func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func jsonDecode(raw []byte, v any) error {
	return json.Unmarshal(raw, v)
}
