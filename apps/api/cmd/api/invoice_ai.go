package main

import (
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/purchasing"
	"pos/api/internal/modules/purchasing/invoiceai"
	"pos/api/internal/platform/config"
	"pos/api/internal/platform/storage"
)

// invoicePurchasing sets up the invoice scan of the module inventory.purchasing (PAR-22): the reader chosen by
// INVOICE_AI_PROVIDER, the same object store as the product photos, and the file service that knows the quota. The
// provider name was checked when the configuration loaded, so a failure here can only be "none".
func invoicePurchasing(svc *purchasing.Service, cfg config.Config, blobs storage.Store, files platformapi.Files) *purchasing.Service {
	reader, err := invoiceai.New(cfg.InvoiceAIProvider)
	if err != nil {
		reader = invoiceai.None{}
	}
	return svc.WithInvoiceAI(reader, blobs, files, cfg.StorageMaxBytes)
}
