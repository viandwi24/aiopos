package main

import (
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/bundles"
	bundlesapi "pos/api/internal/modules/bundles/api"
)

// registerBundlesSync lets devices pull what each bundle holds (PAR-17). The entity is served to every device;
// whether the module is on decides what the app shows. There is no mutation: a bundle is sold as one product and
// its components leave stock on the server from the paid order.
func registerBundlesSync(s *coresync.Service) {
	s.RegisterEntity(bundlesapi.EntityBundle, bundles.BundleReader())
}
