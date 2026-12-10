# CI/CD dan lingkungan

Status: rancangan; dibangun di Sprint 0 (butir D7 di `docs/pre-sprint-checklist.md`).

## 1. Lingkungan

| Lingkungan | Untuk | Data | Deploy |
|---|---|---|---|
| Lokal | Pengembangan | Seed demo | `bun run dev` |
| Pratinjau | Meninjau PR yang mengubah web | Seed demo, database bersama pratinjau | Otomatis per PR (web saja) |
| Staging | Uji integrasi, QA, demo, sandbox penyedia | Seed demo + data uji QA | Otomatis dari `main` |
| Produksi | Pengguna nyata | Asli | Manual dengan persetujuan, dari tag rilis |

Staging saat ini: Dokploy `lunar-axel-apps` (stack di `deploy/staging/compose.yaml`, rincian di `deploy/README.md`). Lokasi hosting dan penyedia awan untuk produksi belum diputuskan (Q11). Usulan: wilayah Jakarta dari penyedia awan besar, dengan Postgres terkelola, object storage, dan kontainer terkelola.

Deploy staging paritas (variabel lingkungan, mock penyedia untuk penguji, urutan deploy, migrasi otomatis sampai 0063, seed `web,seed`, `rls-check.sh`, `smoke.sh`): checklist di `deploy/README.md` bagian "Checklist deploy staging paritas". Aturannya: setiap variabel yang dibaca `config.go` harus diteruskan di `deploy/staging/compose.yaml` sebagai `${NAMA:-}` (atau `:?` bila benar-benar wajib) dan tercatat di tabel README.

## 2. Pipeline

```
PR dibuka  (.gitea/workflows/ci.yml; = `bun run ci` di lokal; langkah di bawah dibuat bertahap)
  ├─ judul PR sesuai Conventional Commits (commitlint)
  ├─ hasil generate tidak basi (`bun run gen` + git diff)
  ├─ Biome, gofmt, go vet, svelte-check
  ├─ pemeriksaan repo: ukuran berkas, aturan impor, dokumen
  ├─ build API dan web
  ├─ tes unit Go dan TS, vektor uji uang
  ├─ tes integrasi dengan Postgres (termasuk RLS)
  ├─ tes kontrak OpenAPI
  ├─ simulasi sinkron (singkat)
  ├─ E2E alur utama
  ├─ anggaran bundel, pemindaian dependensi dan rahasia
  └─ deploy pratinjau web

Merge ke main
  ├─ semua di atas
  ├─ release-please memperbarui PR rilis per komponen
  ├─ build image kontainer API (Dockerfile Go ke distroless), versi dan SHA ditanam lewat -ldflags
  ├─ migrasi staging, deploy staging
  └─ build Android (internal testing)

Tag rilis api-vX.Y.Z / pos-vX.Y.Z / web-vX.Y.Z (dari PR rilis release-please)
  ├─ persetujuan manual
  ├─ migrasi produksi (tambah dulu; lihat coding-standards.md bagian 4)
  ├─ deploy API bertahap; selesai hanya jika GET /health menunjukkan versi dan commit baru
  └─ unggah Android ke jalur rilis Google Play
```

Setiap malam: simulasi sinkron panjang, E2E lengkap, uji kinerja.

Workflow aktif: `.gitea/workflows/ci.yml`. `release.yml`, `deploy-api.yml`, `android.yml` di `.github/workflows/` adalah arsip rancangan GitHub (belum aktif; Gitea tidak membacanya selama `.gitea/workflows/` ada). Alur Git: `docs/engineering/git-workflow.md`.

### CI di Gitea Actions

Status 2026-12-08: workflow sudah ada tetapi **belum ada runner** (runner terisolasi menyusul, disiapkan Keith). Sampai runner ada, pengerja menjalankan CI sendiri dan menulis hasilnya di deskripsi PR.

Satu perintah lokal, langkah sama dengan workflow:

```
bun run tools:gitleaks   # sekali: pasang gitleaks 8.30.1 ke .tools/bin (tanpa sudo, checksum diverifikasi)
bun run ci               # commitlint, gen tanpa diff, Biome, bun run check, gitleaks
```

| Langkah | Isi |
|---|---|
| commits | judul PR (`PR_TITLE`, di CI) dan commit `origin/main..HEAD` mengikuti Conventional Commits |
| gen | `bun run gen` tidak mengubah berkas |
| biome | `biome ci .` |
| check | `bun run check`: aturan repo (termasuk validasi `.gitea/workflows/*.yml`), Go, TS, tes |
| gitleaks | pindai seluruh riwayat git |

Aturan workflow:

- Tanpa `uses:`. Action biasanya diunduh dari github.com; CI harus jalan tanpa layanan GitHub dan tanpa token GitHub. Semua langkah berupa shell (dicek `scripts/check-workflows.ts`).
- Checkout lewat `git fetch` dengan token job Gitea (`github.token`), riwayat penuh untuk commitlint dan gitleaks.
- Bun dan Go dipasang dari rilis resmi ke `$HOME/.local` di job (versi di `env:` workflow). Tanpa sudo.
- Postgres 18 sebagai service container `db`; di dalam job host-nya `db`, bukan `localhost`. Lokal: `DATABASE_URL` ke Postgres di `localhost` (lihat `deploy/README.md`).
- Syarat runner: label `ubuntu-latest` berbasis Docker (untuk service container), image berisi `git`, `curl`, `unzip`, `tar`. Runner tidak didaftarkan oleh tim; minta Keith.
- `bun run check` dan CI sama-sama merah selama `docs/` punya rujukan jalur yang tidak ada; perbaiki dokumennya, jangan melonggarkan cek.

Yang belum ada di workflow (menunggu kodenya): tes integrasi RLS, kontrak OpenAPI, E2E, anggaran bundel, deploy pratinjau.

### Pekerjaan malam

`.gitea/workflows/nightly.yml` menjalankan simulasi sinkron panjang (8 perangkat x 1.500 penjualan), ukuran kinerja server, dan pemindaian dependensi. Cara dan arti hasilnya: `docs/engineering/testing-strategy.md` bagian 6. Belum ada runner, jadi dijalankan dengan tangan sebelum rilis. Uji backup dan restore: `scripts/db-backup-restore-test.sh` (`docs/engineering/incident-runbook.md`).

## 3. Rilis Android

| Jalur Google Play | Untuk |
|---|---|
| Internal testing | Tim; setiap merge ke `main` |
| Closed testing | Usaha pilot |
| Production | Umum, dengan peluncuran bertahap (misalnya 10%, 50%, 100%) |

- Server menyimpan versi minimum yang didukung. Perangkat di bawahnya diminta memperbarui, tetapi sinkron push tetap diterima (`docs/architecture/api-conventions.md` bagian 7).
- Pembaruan aplikasi yang mengubah format penyimpanan lokal wajib menyertakan migrasi lokal dan diuji dengan data dari versi sebelumnya.

## 4. Migrasi database

1. Migrasi berjalan sebelum kode baru dideploy, dan harus kompatibel dengan kode lama.
2. Migrasi yang menghapus atau mengubah nama dipisah ke rilis berikutnya.
3. Cadangan otomatis harian dan pemulihan titik waktu dari penyedia; uji pemulihan dilakukan sebelum pilot dan setiap tiga bulan.

## 5. Flag fitur

- Flag disimpan di database, bisa diatur per usaha.
- Dipakai untuk: mengaktifkan fitur ke usaha pilot dulu, mematikan fitur yang bermasalah tanpa rilis, dan uji harga.
- Flag dihapus dari kode paling lambat dua rilis setelah fitur dibuka untuk semua.

## 6. Rollback

- API: deploy ulang image sebelumnya. Karena migrasi selalu kompatibel ke belakang, rollback tidak butuh migrasi turun.
- Android: hentikan peluncuran bertahap; versi lama tetap berjalan karena server mendukung beberapa versi.
- Web: deploy ulang build sebelumnya.
