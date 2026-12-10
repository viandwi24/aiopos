import type { ApiClient, Schemas } from "@pos/contracts";
import { guard, type Result } from "../api/result.js";
import { uuidv7 } from "../ids.js";
import type { Settings } from "../settings/form.js";

export type StoredFile = Schemas["StoredFile"];
export type StorageUsage = Schemas["StorageUsage"];
export type FileKind = "product_image" | "logo";

/**
 * Photos, logo and storage of the admin web (PAR-01). A picture is read with the session cookie through fetch and shown
 * from an object URL, because an `<img>` on another origin would not carry the cookie. Each file id is read once per
 * page visit: the bytes of a file never change.
 */
export class FilesApi {
  readonly #urls = new Map<string, Promise<string | null>>();

  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  /** The id is made here (UUIDv7), so a retry of the same upload is the same file, not a second one. */
  upload(file: File, kind: FileKind, id: string = uuidv7()): Promise<Result<StoredFile>> {
    return guard(() =>
      this.client.POST("/files", {
        params: { header: this.#header() },
        // The contract types the file as a string; the multipart body is built here.
        body: { file: file as unknown as string, kind, id },
        bodySerializer: () => {
          const form = new FormData();
          form.append("kind", kind);
          form.append("id", id);
          form.append("file", file, file.name);
          return form;
        },
      }),
    );
  }

  usage(): Promise<Result<StorageUsage>> {
    return guard(() => this.client.GET("/storage/usage", { params: { header: this.#header() } }));
  }

  /** null removes the logo. Needs settings.manage; not sensitive. */
  setLogo(fileId: string | null): Promise<Result<Settings>> {
    return guard(() =>
      this.client.PUT("/settings/logo", { params: { header: this.#header() }, body: { file_id: fileId } }),
    );
  }

  /** An object URL of the picture, or null when it cannot be read (gone, offline). Kept for the life of the page. */
  imageUrl(fileId: string, thumb = true): Promise<string | null> {
    const key = `${this.business() ?? ""}:${fileId}:${thumb ? "t" : "f"}`;
    let url = this.#urls.get(key);
    if (!url) {
      url = this.#read(fileId, thumb);
      this.#urls.set(key, url);
      void url.then((u) => {
        if (u === null) this.#urls.delete(key);
      });
    }
    return url;
  }

  async #read(fileId: string, thumb: boolean): Promise<string | null> {
    try {
      const params = { header: this.#header(), path: { file_id: fileId } };
      const answer = thumb
        ? await this.client.GET("/files/{file_id}/thumb", { params, parseAs: "blob" })
        : await this.client.GET("/files/{file_id}", { params, parseAs: "blob" });
      if (!answer.response.ok || !(answer.data instanceof Blob)) return null;
      return URL.createObjectURL(answer.data);
    } catch {
      return null;
    }
  }
}
