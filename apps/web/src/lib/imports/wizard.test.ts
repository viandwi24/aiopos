import { describe, expect, test } from "bun:test";
import {
  blockedNote,
  committable,
  counts,
  errorsByRow,
  fileProblem,
  fileSize,
  type ImportResult,
  importProblemText,
  MAX_BYTES,
  resultLine,
} from "./wizard.js";

function report(over: Partial<ImportResult> = {}): ImportResult {
  return {
    import_id: null,
    dry_run: true,
    committed: false,
    mode: "all_or_nothing",
    total_rows: 4,
    valid_rows: 3,
    created: 0,
    updated: 0,
    skipped: 0,
    errors: [
      { row: 4, column: "harga jual", code: "not_rupiah", message: "Harga bukan rupiah" },
      { row: 2, column: "", code: "x", message: "a" },
      { row: 4, column: "nama", code: "required", message: "Nama kosong" },
    ],
    rows: [
      { row: 2, action: "create", name: "Kopi", sku: "K1", product_id: null },
      { row: 3, action: "update", name: "Teh", sku: "T1", product_id: "p" },
      { row: 5, action: "skip", name: "Roti", sku: "R1", product_id: "p2" },
      { row: 4, action: "error", name: "", sku: "", product_id: null },
    ],
    ...over,
  };
}

describe("file checks", () => {
  test("type and size", () => {
    expect(fileProblem(null)).not.toBeNull();
    expect(fileProblem({ name: "produk.xls", size: 10 })).toContain(".xlsx");
    expect(fileProblem({ name: "produk.XLSX", size: MAX_BYTES })).toBeNull();
    expect(fileProblem({ name: "produk.csv", size: MAX_BYTES + 1 })).toContain("2 MB");
  });

  test("display sizes", () => {
    expect(fileSize(500)).toBe("500 B");
    expect(fileSize(12_000)).toBe("12 KB");
    expect(fileSize(1_468_006)).toBe("1,4 MB");
    expect(fileSize(2 * 1024 * 1024)).toBe("2 MB");
  });
});

describe("reading the report", () => {
  test("a dry run counts per-row actions; a commit uses the server's totals", () => {
    expect(counts(report())).toEqual({ total: 4, valid: 3, invalid: 1, create: 1, update: 1, skip: 1 });
    const saved = report({ dry_run: false, committed: true, created: 7, updated: 2, skipped: 1 });
    expect(counts(saved)).toMatchObject({ create: 7, update: 2, skip: 1 });
  });

  test("all-or-nothing with a wrong row writes nothing; valid-only writes the good rows", () => {
    expect(committable(report(), "all_or_nothing")).toBe(0);
    expect(committable(report(), "valid_only")).toBe(2);
    expect(committable(report({ valid_rows: 4 }), "all_or_nothing")).toBe(2);
    expect(blockedNote(report(), "all_or_nothing")).toContain("1 baris salah");
    expect(blockedNote(report(), "valid_only")).toContain("dilewati");
    expect(blockedNote(report({ valid_rows: 4 }), "valid_only")).toBeNull();
  });

  test("errors are grouped per row in file order", () => {
    const grouped = errorsByRow(report().errors);
    expect(grouped.map((g) => g.row)).toEqual([2, 4]);
    expect(grouped[1]?.items.map((e) => e.column)).toEqual(["harga jual", "nama"]);
  });

  test("result line and known refusals", () => {
    expect(resultLine(report({ committed: true, created: 3, updated: 1, skipped: 2 }))).toBe(
      "3 produk atau varian baru, 1 diperbarui, 2 dilewati.",
    );
    expect(resultLine(report())).toBe("Tidak ada yang disimpan.");
    expect(importProblemText({ status: 422, code: "import_outlet_required" })).toContain("outlet");
    expect(importProblemText({ status: 413, code: "" })).toContain("2 MB");
  });
});
