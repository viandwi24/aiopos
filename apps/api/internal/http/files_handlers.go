package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/http/gen"
	purchasingapi "pos/api/internal/modules/purchasing/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// filesHandlers serves uploaded images: the upload, the two read routes and the storage page (PAR-01,
// docs/specs/platform.md "Penyimpanan berkas"). Who may call is the route policy table; which permission the
// upload needs depends on the kind, so the handler checks that one.
type filesHandlers struct {
	svc      platform.Files
	maxBytes int64
}

type apiWithFiles struct {
	gen.ServerInterface
	*filesHandlers
}

// uploadSlack is room for the multipart framing around the file itself.
const uploadSlack = 64 << 10

// bodyLimit is httpx.BodyLimit with a larger limit for the routes that take a file: POST /v1/files (an image) and
// POST /v1/purchasing/invoice-scans (an image or a PDF, PAR-22).
func bodyLimit(def, upload int64) httpx.Middleware {
	std := httpx.BodyLimit(def)
	invoiceMax := max(upload, purchasingapi.MaxInvoicePDFBytes)
	up := httpx.BodyLimit(max(upload, def) + uploadSlack)
	inv := httpx.BodyLimit(max(invoiceMax, def) + uploadSlack)
	return func(next http.Handler) http.Handler {
		s, u, i := std(next), up(next), inv(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/v1/files" && upload > def:
				u.ServeHTTP(w, r)
			case r.Method == http.MethodPost && r.URL.Path == "/v1/purchasing/invoice-scans":
				i.ServeHTTP(w, r)
			default:
				s.ServeHTTP(w, r)
			}
		})
	}
}

func (a apiWithFiles) PostFiles(w http.ResponseWriter, r *http.Request, _ gen.PostFilesParams) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteProblem(w, r, apperr.ErrBodyTooLarge)
			return
		}
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Kirim berkas sebagai multipart/form-data dengan kolom file dan kind."))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	kind := r.FormValue("kind")
	need := auth.CatalogManage
	switch kind {
	case platform.FileProductImage:
	case platform.FileLogo:
		need = auth.SettingsManage
	default:
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("kind", "invalid", "Jenis berkas harus product_image atau logo."))
		return
	}
	if !p.Perms.Has(need) {
		httpx.WriteProblem(w, r, apperr.ErrForbidden)
		return
	}
	in := platform.UploadFile{Kind: kind}
	if v := r.FormValue("id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("id", "invalid", "Bukan UUID."))
			return
		}
		in.ID = id
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("file", "required", "Pilih gambar JPEG atau PNG."))
		return
	}
	defer f.Close()
	// The file name and the declared type are never looked at: the service reads the bytes.
	data, err := io.ReadAll(io.LimitReader(f, a.maxBytes+1))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	in.Data = data
	file, err := a.svc.Upload(r.Context(), p.BusinessID, in, actorOf(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, gen.StoredFile{
		Id: file.ID, Kind: gen.StoredFileKind(file.Kind), ContentType: gen.StoredFileContentType(file.ContentType),
		Bytes: file.Bytes, Width: int(file.Width), Height: int(file.Height), CreatedAt: file.CreatedAt,
	})
}

func (a apiWithFiles) GetFilesFileId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetFilesFileIdParams) {
	a.serve(w, r, id, false)
}

func (a apiWithFiles) GetFilesFileIdThumb(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetFilesFileIdThumbParams) {
	a.serve(w, r, id, true)
}

func (a apiWithFiles) serve(w http.ResponseWriter, r *http.Request, id uuid.UUID, thumb bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	c, err := a.svc.Open(r.Context(), p.BusinessID, id, thumb)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	defer c.Body.Close()
	// A file's bytes never change (a new photo is a new file), so the browser may keep it for good; "private"
	// because the URL alone is not a credential.
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	writeImage(w, c)
	_, _ = io.Copy(w, c.Body)
}

// writeImage sets the headers of an inline image with a fixed name (nothing the user typed reaches a header).
func writeImage(w http.ResponseWriter, c platform.FileContent) {
	h := w.Header()
	h.Set("Content-Type", c.ContentType)
	h.Set("Content-Disposition", `inline; filename="gambar"`)
	h.Set("X-Content-Type-Options", "nosniff")
	if c.Size > 0 {
		h.Set("Content-Length", strconv.FormatInt(c.Size, 10))
	}
	w.WriteHeader(http.StatusOK)
}

func (a apiWithFiles) GetStorageUsage(w http.ResponseWriter, r *http.Request, _ gen.GetStorageUsageParams) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	u, err := a.svc.Usage(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.StorageUsage{
		UsedBytes: u.UsedBytes, QuotaBytes: u.QuotaBytes, FileCount: u.FileCount, MaxUploadBytes: u.MaxUploadBytes,
	})
}

func (a apiWithFiles) PutSettingsLogo(w http.ResponseWriter, r *http.Request, _ gen.PutSettingsLogoParams) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	var in struct {
		FileID *uuid.UUID `json:"file_id"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	s, err := a.svc.SetLogo(r.Context(), p.BusinessID, in.FileID, actorOf(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenSettings(s))
}
