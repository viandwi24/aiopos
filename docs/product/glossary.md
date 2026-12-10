# Glosarium

Satu istilah, satu arti. Kolom "Di kode" adalah nama yang dipakai di database, API, dan kode. Kolom "Di layar" adalah kata yang dilihat pengguna.

| Istilah | Di kode | Di layar | Arti |
|---|---|---|---|
| Akun | `user` | Akun | Identitas orang yang bisa masuk ke admin web. Tidak terikat ke satu usaha. |
| Usaha | `business` | Usaha | Tenant. Ruang data terpisah, misalnya "Cafe 1". Semua data lain milik satu usaha. |
| Keanggotaan | `membership` | Staf | Hubungan satu orang dengan satu usaha: peran, PIN, izin. Staf tanpa akun tetap punya keanggotaan. |
| Outlet | `outlet` | Outlet | Lokasi fisik tempat transaksi terjadi. |
| Perangkat | `device` | Perangkat | Tablet, HP, atau komputer yang sudah dipasangkan ke satu outlet dengan satu peran. |
| Peran perangkat | `device.role` | Jenis perangkat | Kasir, layar pelanggan, kiosk, layar dapur, layar antrean. MVP: kasir. |
| Laci kas | `cash_drawer` | Laci kas | Tempat uang tunai, terikat ke satu perangkat. |
| Shift | `shift` | Shift | Rentang waktu satu laci dari buka sampai tutup. |
| Kas seharusnya | `expected_cash` | Kas seharusnya | Uang yang menurut sistem ada di laci. |
| Tutup kasir buta | `blind_close` | — | Menutup shift tanpa melihat kas seharusnya. |
| Pesanan | `order` | Pesanan / Transaksi | Satu penjualan. Di layar kasir disebut pesanan; di laporan disebut transaksi. |
| Baris | `order_line` | Item | Satu produk dalam pesanan. |
| Varian | `product_variant` | Varian | Bentuk produk dengan harga sendiri, misalnya Regular dan Large. |
| Opsi tambahan | `modifier` | Pilihan | Tambahan pada baris, misalnya level gula atau extra shot. |
| Tagihan terbuka | `order.status = open` | Tagihan / Meja | Pesanan yang disimpan dan belum dibayar. |
| Pembayaran | `payment` | Pembayaran | Satu penerimaan uang dengan satu metode. Satu pesanan bisa punya banyak. |
| Metode | `payment_method` | Metode bayar | Yang dilihat kasir: Tunai, QRIS, Kartu, Kasbon. |
| Penyedia | `payment_provider` | — | Pihak yang memproses metode, misalnya gateway QRIS. Tidak dilihat kasir. |
| Kasbon | `receivable` | Kasbon | Utang pelanggan. Di laporan keuangan disebut piutang. |
| Batal | `void` | Batalkan | Membatalkan baris atau pesanan yang **belum dibayar**. |
| Refund | `refund` | Refund | Mengembalikan uang atas pesanan yang **sudah dibayar**. |
| Persetujuan | `approval` | PIN supervisor | Izin satu kali dari staf berwenang di perangkat yang sama. |
| Izin | `permission` | Izin | Hak melakukan satu aksi, misalnya `order.refund`. |
| Kanal | `channel` | Sumber | Dari mana pesanan datang: kasir, kiosk, QR, online. |
| Tipe pesanan | `order_type` | Di tempat / Bawa pulang / Antar | Cara pesanan diserahkan. |
| Cap transaksi | — | — | Usaha, outlet, perangkat, shift, pelaku, kanal yang dicatat otomatis di setiap transaksi. |
| Modul | `module` | Modul | Kemampuan tambahan yang dinyalakan per usaha. |
| Slot | `ui_slot` | — | Tempat di layar yang boleh diisi modul. |
| Kejadian | `event` | — | Catatan bahwa sesuatu telah terjadi, misalnya `order.paid`. |
| Mutasi | `mutation` | — | Perubahan yang dibuat perangkat dan dikirim ke server saat sinkron. |
| Kotak keluar | `outbox` | Menunggu sinkron | Antrean mutasi yang belum diterima server. |
| Kursor sinkron | `sync_cursor` | — | Posisi terakhir perubahan server yang sudah diterima perangkat. |
| Gerakan stok | `stock_movement` | Riwayat stok | Satu perubahan jumlah stok dengan alasannya. |
| Pembayaran yatim | `orphan_payment` | Pembayaran tanpa pesanan | Pembayaran QRIS yang masuk setelah tagihannya dibatalkan atau kedaluwarsa. |
| Basis poin | `bp` | — | Satuan persen di kode: 100 bp = 1%. |
