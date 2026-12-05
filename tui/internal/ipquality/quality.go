package ipquality

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"
)

var (
	lookupHedge      = time.Second
	lookupTimeout    = 8 * time.Second
	maxQualityBody   = int64(64 << 10)
	browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

type GetFunc func(ctx context.Context, url string) (int, []byte, error)

type qualitySource struct {
	id    string
	url   func(string) string
	parse func(ip string, fields map[string]any) (*Quality, bool, error)
}

// Timed-out answers are retried by a later wave before the lookup is settled.
var qualityWaves = [][]qualitySource{
	{
		{SourceIdentMe, func(string) string { return "https://ident.me/json" }, parseIdentMe},
		{SourceIpApiCom, func(ip string) string {
			return "http://ip-api.com/json/" + ip + "?fields=status,isp,org,as,mobile,proxy,hosting"
		}, parseIpApiCom},
		{SourceIpQuery, func(ip string) string {
			return "https://api.ipquery.io/" + ip + "?format=json"
		}, parseIpQuery},
	},
	{{SourceIpLocate, func(ip string) string { return "https://iplocate.io/api/lookup/" + ip }, parseIpLocate}},
	{{SourceIpApiIs, func(ip string) string { return "https://api.ipapi.is/?q=" + ip }, parseIpApiIs}},
	{{SourceProxyCheck, func(ip string) string { return "https://proxycheck.io/v3/" + ip }, parseProxyCheck}},
}

type sourceFailure struct {
	status FailureStatus
}

func (e *sourceFailure) Error() string { return string(e.status) }

type lookupAnswer struct {
	quality  *Quality
	inferred bool
	failure  *Failure
}

func Lookup(ctx context.Context, ip string, get GetFunc) (*Quality, error) {
	if get == nil {
		get = DefaultGet
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	total := 0
	for _, wave := range qualityWaves {
		total += len(wave)
	}
	answers := make(chan lookupAnswer, total)
	wave := 0
	inFlight := 0
	var fallback *Quality
	failures := make([]Failure, 0, total)

	launch := func() {
		if wave >= len(qualityWaves) {
			return
		}
		sources := qualityWaves[wave]
		wave++
		inFlight += len(sources)
		for _, source := range sources {
			go func(source qualitySource) {
				answers <- querySource(ctx, source, ip, get)
			}(source)
		}
	}
	launch()

	var timer *time.Timer
	var timerC <-chan time.Time
	arm := func() {
		if timer != nil {
			timer.Stop()
		}
		timerC = nil
		if wave < len(qualityWaves) {
			timer = time.NewTimer(lookupHedge)
			timerC = timer.C
		}
	}
	arm()

	for {
		if inFlight == 0 && wave >= len(qualityWaves) {
			if fallback != nil {
				return fallback, nil
			}
			sort.SliceStable(failures, func(i, j int) bool {
				return sourceIndex(failures[i].Source) < sourceIndex(failures[j].Source)
			})
			return nil, &FailureError{Failures: failures}
		}
		select {
		case <-ctx.Done():
			return nil, &FailureError{Failures: []Failure{{Status: StatusTimeout}}}
		case <-timerC:
			launch()
			arm()
		case answer := <-answers:
			inFlight--
			if answer.failure != nil {
				failures = append(failures, *answer.failure)
				if inFlight == 0 && wave < len(qualityWaves) {
					launch()
					arm()
				}
				continue
			}
			if answer.inferred {
				if fallback == nil {
					fallback = answer.quality
				}
				if inFlight == 0 && wave < len(qualityWaves) {
					launch()
					arm()
				}
				continue
			}
			return answer.quality, nil
		}
	}
}

func querySource(ctx context.Context, source qualitySource, ip string, get GetFunc) lookupAnswer {
	status, body, err := get(ctx, source.url(ip))
	if err != nil {
		return lookupAnswer{failure: &Failure{Source: source.id, Status: statusOf(ctx, err)}}
	}
	if status == http.StatusTooManyRequests {
		return lookupAnswer{failure: &Failure{Source: source.id, Status: StatusRateLimited}}
	}
	if status != http.StatusOK {
		return lookupAnswer{failure: &Failure{Source: source.id, Status: StatusFailed}}
	}
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		return lookupAnswer{failure: &Failure{Source: source.id, Status: StatusFailed}}
	}
	quality, inferred, parseErr := source.parse(ip, fields)
	if parseErr != nil {
		return lookupAnswer{failure: &Failure{Source: source.id, Status: statusOf(ctx, parseErr)}}
	}
	if quality == nil {
		return lookupAnswer{failure: &Failure{Source: source.id, Status: StatusNoType}}
	}
	return lookupAnswer{quality: quality, inferred: inferred}
}

func statusOf(ctx context.Context, err error) FailureStatus {
	var failure *sourceFailure
	if errors.As(err, &failure) {
		return failure.status
	}
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		return StatusTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return StatusTimeout
	}
	return StatusFailed
}

func HTTPGet(client *http.Client) GetFunc {
	if client == nil {
		client = &http.Client{Timeout: lookupTimeout}
	}
	return func(ctx context.Context, url string) (int, []byte, error) {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return 0, nil, err
		}
		request.Header.Set("User-Agent", browserUserAgent)
		response, err := client.Do(request)
		if err != nil {
			return 0, nil, err
		}
		defer response.Body.Close()
		body, err := io.ReadAll(io.LimitReader(response.Body, maxQualityBody))
		return response.StatusCode, body, err
	}
}

var DefaultGet = HTTPGet(nil)

func parseIdentMe(ip string, fields map[string]any) (*Quality, bool, error) {
	if text(fields["ip"]) != ip {
		return nil, false, &sourceFailure{status: StatusIPMismatch}
	}
	return newQuality(ip, SourceIdentMe, declaredType(text(fields["type"])), false,
		text(fields["aso"]), asnOf(fields["asn"]), false, false, false, false), false, nil
}

func parseIpApiCom(ip string, fields map[string]any) (*Quality, bool, error) {
	if text(fields["status"]) != "success" {
		return nil, false, &sourceFailure{status: StatusFailed}
	}
	kind := pickType(flag(fields["hosting"]), flag(fields["mobile"]), "")
	inferred := kind == ""
	if kind == "" {
		kind = TypeResidential
	}
	organization := text(fields["org"])
	if organization == "" {
		organization = text(fields["isp"])
	}
	return newQuality(ip, SourceIpApiCom, kind, inferred, organization,
		asnOf(fields["as"]), flag(fields["proxy"]), false, false, false), inferred, nil
}

func parseIpQuery(ip string, fields map[string]any) (*Quality, bool, error) {
	risk := object(fields["risk"])
	isp := object(fields["isp"])
	kind := pickType(flag(risk["is_datacenter"]), flag(risk["is_mobile"]), "")
	inferred := kind == ""
	if kind == "" {
		kind = TypeResidential
	}
	organization := text(isp["org"])
	if organization == "" {
		organization = text(isp["isp"])
	}
	return newQuality(ip, SourceIpQuery, kind, inferred, organization,
		asnOf(isp["asn"]), flag(risk["is_proxy"]), flag(risk["is_vpn"]),
		flag(risk["is_tor"]), false), inferred, nil
}

func parseIpLocate(ip string, fields map[string]any) (*Quality, bool, error) {
	privacy := object(fields["privacy"])
	company := object(fields["company"])
	asn := object(fields["asn"])
	declared := declaredType(text(company["type"]))
	if declared == "" {
		declared = declaredType(text(asn["type"]))
	}
	kind := pickType(flag(privacy["is_hosting"]), false, declared)
	organization := text(company["name"])
	if organization == "" {
		organization = text(asn["name"])
	}
	return newQuality(ip, SourceIpLocate, kind, false, organization,
		asnOf(asn["asn"]), flag(privacy["is_proxy"]), flag(privacy["is_vpn"]),
		flag(privacy["is_tor"]), flag(privacy["is_abuser"])), false, nil
}

func parseProxyCheck(ip string, fields map[string]any) (*Quality, bool, error) {
	status := text(fields["status"])
	if status == "denied" {
		return nil, false, &sourceFailure{status: StatusRateLimited}
	}
	if status != "ok" && status != "warning" {
		return nil, false, &sourceFailure{status: StatusFailed}
	}
	result := object(fields[ip])
	network := object(result["network"])
	detections := object(result["detections"])
	networkType := text(network["type"])
	var declared Type
	switch networkType {
	case "Residential":
		declared = TypeResidential
	case "Business":
		declared = TypeBusiness
	}
	kind := pickType(flag(detections["hosting"]) || networkType == "Hosting",
		networkType == "Wireless", declared)
	return newQuality(ip, SourceProxyCheck, kind, false, text(network["organisation"]),
		asnOf(network["asn"]), flag(detections["proxy"]), flag(detections["vpn"]),
		flag(detections["tor"]), false), false, nil
}

func parseIpApiIs(ip string, fields map[string]any) (*Quality, bool, error) {
	company := object(fields["company"])
	asn := object(fields["asn"])
	declared := declaredType(text(company["type"]))
	if declared == "" {
		declared = declaredType(text(asn["type"]))
	}
	kind := pickType(flag(fields["is_datacenter"]), flag(fields["is_mobile"]), declared)
	organization := text(company["name"])
	if organization == "" {
		organization = text(asn["org"])
	}
	return newQuality(ip, SourceIpApiIs, kind, false, organization,
		asnOf(asn["asn"]), flag(fields["is_proxy"]), flag(fields["is_vpn"]),
		flag(fields["is_tor"]), flag(fields["is_abuser"])), false, nil
}

func newQuality(ip, source string, kind Type, inferred bool, organization string, asn int, proxy, vpn, tor, abuser bool) *Quality {
	if kind == "" {
		return nil
	}
	return &Quality{
		IP:           ip,
		Source:       source,
		Type:         kind,
		Organization: organization,
		ASN:          asn,
		IsProxy:      proxy,
		IsVPN:        vpn,
		IsTor:        tor,
		IsAbuser:     abuser,
		Inferred:     inferred,
	}
}

func pickType(hosting, mobile bool, declared Type) Type {
	if hosting || declared == TypeHosting {
		return TypeHosting
	}
	if mobile {
		return TypeMobile
	}
	return declared
}

func declaredType(value string) Type {
	switch strings.ToLower(value) {
	case "isp":
		return TypeResidential
	case "business", "education", "government", "banking":
		return TypeBusiness
	case "hosting":
		return TypeHosting
	default:
		return ""
	}
}

func object(value any) map[string]any {
	if mapping, ok := value.(map[string]any); ok {
		return mapping
	}
	return map[string]any{}
}

func flag(value any) bool {
	boolean, ok := value.(bool)
	return ok && boolean
}

func text(value any) string {
	textValue, ok := value.(string)
	if !ok {
		return ""
	}
	return textValue
}
