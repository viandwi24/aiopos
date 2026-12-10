// Default words of the shared components, in Indonesian. Apps may pass their own `labels`.
export const uiMessages = {
  numpad: {
    group: "Papan angka",
    back: "Hapus satu angka",
    clear: "Hapus semua",
    submit: "Lanjut",
    pinValue: (filled: number, total: number) => `${filled} dari ${total} angka terisi`,
  },
  field: {
    required: "wajib diisi",
  },
  stepper: {
    less: "Kurangi",
    more: "Tambah",
    edit: "Ubah jumlah",
  },
  optionGroup: {
    requiredExactly: "Wajib, pilih {count}",
    requiredRange: "Wajib, pilih {min} sampai {max}",
    optionalOne: "Opsional, pilih 1",
    optionalUpTo: "Opsional, sampai {max}",
    free: "Gratis",
  },
  receipt: {
    label: "Pratinjau struk",
    copy: "SALINAN",
    cashier: "Kasir",
    subtotal: "Subtotal",
    discount: "Diskon",
    service: "Layanan",
    tax: "Pajak",
    rounding: "Pembulatan",
    total: "Total",
    change: "Kembali",
    refersTo: "Struk asal",
    customer: "Pelanggan",
    sequence: "No. urut",
    totalQty: "Total qty",
    signature: "Tanda tangan,",
    qr: "Kode QR struk digital",
  },
  /** Words of the component gallery (`@pos/ui/gallery`), the visual contract page both apps show at /contoh. */
  gallery: {
    colours: "Warna",
    buttons: "Tombol",
    primary: "Bayar",
    secondary: "Simpan",
    outline: "Batal",
    ghost: "Lewati",
    danger: "Hapus",
    field: "Kolom isian",
    fieldLabel: "Nama pelanggan",
    fieldPlaceholder: "Contoh: Budi",
    badges: "Status pesanan",
    statusNew: "Baru",
    statusCooking: "Dimasak",
    statusReady: "Siap diambil",
    statusWaiting: "Menunggu bayar",
    dialog: "Dialog",
    dialogOpen: "Buka dialog",
    dialogTitle: "Tutup kasir?",
    dialogBody: "Pesanan yang belum dibayar tetap tersimpan di perangkat ini.",
    dialogConfirm: "Mengerti",
    numbers: "Angka memakai huruf mono",
    numpad: "Papan angka",
    cashReceived: "Uang diterima",
  },
} as const;

export type GalleryLabels = { [K in keyof typeof uiMessages.gallery]: string };

export type NumpadLabels = {
  group: string;
  back: string;
  clear: string;
  submit: string;
};

export type StepperLabels = { [K in keyof typeof uiMessages.stepper]: string };

export type ReceiptLabels = { [K in keyof typeof uiMessages.receipt]: string };

export type OptionGroupLabels = { [K in keyof typeof uiMessages.optionGroup]: string };
