# Rencana kerja

Rencana tertulis membuat pekerjaan besar bisa dilanjutkan oleh orang atau agent lain tanpa kehilangan konteks.

- `docs/plans/active/` — rencana yang sedang dikerjakan.
- `docs/plans/done/` — rencana yang sudah selesai digabung. Tidak dihapus; jadi riwayat alasan.

Kapan wajib: pekerjaan lebih dari satu PR, menyentuh lebih dari satu domain, atau mengubah uang, sinkron, RLS, atau pembayaran.

## Templat

Salin ke `docs/plans/active/<ID>-<ringkas>.md`:

```markdown
# <ID> · <judul>

Status: aktif | tertahan (alasan) | selesai
Pemilik: <nama>
Spec: docs/specs/<modul>.md
ADR terkait: —

## Tujuan
Satu paragraf: apa yang berubah untuk pengguna.

## Di luar lingkup
- ...

## Langkah
- [ ] 1. Migrasi ... (berkas)
- [ ] 2. Domain ... (berkas)
- [ ] 3. Endpoint atau mutasi ...
- [ ] 4. UI ...
- [ ] 5. Tes kriteria terima ...

## Keputusan selama pengerjaan
- YYYY-MM-DD: ... karena ...

## Bukti selesai
Tautan PR, output `bun run check`, tangkapan layar.
```

Perbarui kotak centang dan "Keputusan selama pengerjaan" saat bekerja. Agent yang melanjutkan pekerjaan membaca berkas ini lebih dulu.
