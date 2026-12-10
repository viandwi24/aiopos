package main

import (
	"time"

	platform "pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/onlineorders"
	onlineapi "pos/api/internal/modules/onlineorders/api"
	"pos/api/internal/modules/onlineorders/provider"
	"pos/api/internal/platform/config"
	"pos/api/internal/platform/tenant"
)

// registerOnlineSync lets devices pull channels (with their price lists) and incoming orders and push
// the channel of an order and the decision on an incoming one (MOD-06). The entities are served to every
// device; whether the module is on decides what the app shows, and the mutations are refused while it is off.
func registerOnlineSync(s *coresync.Service, switches platformapi.Modules) {
	h := onlineorders.NewHandlers(switches)
	s.RegisterEntity(onlineapi.EntityChannel, onlineorders.ChannelReader())
	s.RegisterEntity(onlineapi.EntityInbound, onlineorders.InboundReader())
	s.Register(onlineapi.MutationTag, h.Tag())
	s.Register(onlineapi.MutationDecide, h.Decide())
}

// newOnlineService builds the service of the module. The provider is the signed-webhook mock only when
// ONLINE_ORDERS_PROVIDER=mock (docs/specs/modules/sales-online-orders.md rule 7); otherwise inbound orders are off.
func newOnlineService(run *tenant.Runner, switches platformapi.Modules, cfg config.Config) *onlineorders.Service {
	opt := onlineorders.Options{Now: time.Now}
	if cfg.OnlineOrdersProvider == config.PaymentProviderMock {
		opt.Provider = provider.Mock{Secret: []byte(cfg.OnlineOrdersMockWebhookSecret)}
	}
	return onlineorders.NewService(run, switches, platform.Business{}, opt)
}
