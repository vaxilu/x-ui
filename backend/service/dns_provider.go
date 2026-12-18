package service

import (
	"fmt"
	"slices"

	"github.com/go-acme/lego/v4/challenge"
	"github.com/go-acme/lego/v4/providers/dns/alidns"
	"github.com/go-acme/lego/v4/providers/dns/cloudflare"
	"github.com/go-acme/lego/v4/providers/dns/digitalocean"
	"github.com/go-acme/lego/v4/providers/dns/godaddy"
	"github.com/go-acme/lego/v4/providers/dns/namecheap"
	"github.com/go-acme/lego/v4/providers/dns/namesilo"
	"github.com/go-acme/lego/v4/providers/dns/route53"
	"github.com/go-acme/lego/v4/providers/dns/tencentcloud"
)

// DNSProviderID 是 DNS 服务商的标识
type DNSProviderID string

const (
	Cloudflare   DNSProviderID = "cloudflare"
	AliDNS       DNSProviderID = "alidns"
	TencentCloud DNSProviderID = "tencentcloud"
	Route53      DNSProviderID = "route53"
	GoDaddy      DNSProviderID = "godaddy"
	DigitalOcean DNSProviderID = "digitalocean"
	Namecheap    DNSProviderID = "namecheap"
	NameSilo     DNSProviderID = "namesilo"
)

// DNSField 是服务商凭据的一个字段；Secret 字段的值不通过接口返回
type DNSField struct {
	Key      string `json:"key"`
	Required bool   `json:"required"`
	Secret   bool   `json:"secret"`
}

// DNSProvider 是一个服务商的凭据字段定义，前端按它渲染表单
type DNSProvider struct {
	ID     DNSProviderID `json:"id"`
	Fields []DNSField    `json:"fields"`
}

func required(key string) DNSField { return DNSField{Key: key, Required: true} }
func secret(key string) DNSField   { return DNSField{Key: key, Required: true, Secret: true} }
func optional(key string) DNSField { return DNSField{Key: key} }

// DNSProviders 是支持的服务商，顺序即前端显示顺序
var DNSProviders = []DNSProvider{
	{ID: Cloudflare, Fields: []DNSField{secret("api_token")}},
	{ID: AliDNS, Fields: []DNSField{required("access_key_id"), secret("access_key_secret")}},
	{ID: TencentCloud, Fields: []DNSField{required("secret_id"), secret("secret_key")}},
	{ID: Route53, Fields: []DNSField{required("access_key_id"), secret("secret_access_key"), required("region"), optional("hosted_zone_id")}},
	{ID: GoDaddy, Fields: []DNSField{required("api_key"), secret("api_secret")}},
	{ID: DigitalOcean, Fields: []DNSField{secret("api_token")}},
	{ID: Namecheap, Fields: []DNSField{required("api_user"), secret("api_key"), optional("client_ip")}},
	{ID: NameSilo, Fields: []DNSField{secret("api_key")}},
}

func (id DNSProviderID) definition() (DNSProvider, bool) {
	i := slices.IndexFunc(DNSProviders, func(p DNSProvider) bool { return p.ID == id })
	if i < 0 {
		return DNSProvider{}, false
	}
	return DNSProviders[i], true
}

// challengeProvider 用凭据构造 lego 的 DNS-01 provider；先取 provider 的默认配置（超时、TTL），再填凭据
func (id DNSProviderID) challengeProvider(c map[string]string) (challenge.Provider, error) {
	switch id {
	case Cloudflare:
		cfg := cloudflare.NewDefaultConfig()
		cfg.AuthToken = c["api_token"]
		return cloudflare.NewDNSProviderConfig(cfg)
	case AliDNS:
		cfg := alidns.NewDefaultConfig()
		cfg.APIKey, cfg.SecretKey = c["access_key_id"], c["access_key_secret"]
		return alidns.NewDNSProviderConfig(cfg)
	case TencentCloud:
		cfg := tencentcloud.NewDefaultConfig()
		cfg.SecretID, cfg.SecretKey = c["secret_id"], c["secret_key"]
		return tencentcloud.NewDNSProviderConfig(cfg)
	case Route53:
		cfg := route53.NewDefaultConfig()
		cfg.AccessKeyID, cfg.SecretAccessKey, cfg.Region, cfg.HostedZoneID = c["access_key_id"], c["secret_access_key"], c["region"], c["hosted_zone_id"]
		return route53.NewDNSProviderConfig(cfg)
	case GoDaddy:
		cfg := godaddy.NewDefaultConfig()
		cfg.APIKey, cfg.APISecret = c["api_key"], c["api_secret"]
		return godaddy.NewDNSProviderConfig(cfg)
	case DigitalOcean:
		cfg := digitalocean.NewDefaultConfig()
		cfg.AuthToken = c["api_token"]
		return digitalocean.NewDNSProviderConfig(cfg)
	case Namecheap:
		cfg := namecheap.NewDefaultConfig()
		cfg.APIUser, cfg.APIKey, cfg.ClientIP = c["api_user"], c["api_key"], c["client_ip"]
		return namecheap.NewDNSProviderConfig(cfg)
	case NameSilo:
		cfg := namesilo.NewDefaultConfig()
		cfg.APIKey = c["api_key"]
		return namesilo.NewDNSProviderConfig(cfg)
	default:
		return nil, fmt.Errorf("未知的 DNS 服务商: %q", id)
	}
}
