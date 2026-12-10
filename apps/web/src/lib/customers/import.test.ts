import { describe, expect, test } from "bun:test";
import {
  blockedNote,
  type CustomerImportResult,
  committable,
  counts,
  errorsByRow,
  fileProblem,
  fileSize,
  resultLine,
} from "./import.js";

function report(over: Partial<CustomerImportResult> = {}): CustomerImportResult {
  return {
    import_id: null,
    dry_run: true,
    committed: false,
    mode: "valid_only",
    total_rows: 5,
    valid_rows: 4,
    created: 2,
    updated: 1,
    skipped: 1,
    errors: [{ row: 4, column: "nomor hp", code: "invalid_phone", message: "Bukan nomor HP." }],
    rows: [
      { row: 2, action: "create", name: "A", phone: "0812", customer_id: null },
      { row: 3, action: "create", name: "B", phone: "0813", customer_id: null },
      { row: 4, action: "error", name: "C", phone: "", customer_id: null },
      { row: 5, action: "update", name: "D", phone: "0814", customer_id: "x" },
      { row: 6, action: "skip", name: "E", phone: "0815", customer_id: "y" },
    ],
    ...over,
  } as CustomerImportResult;
}

describe("customer import wizard", () => {
  test("a dry run counts from the rows, a commit from the totals", () => {
    expect(counts(report())).toEqual({ total: 5, valid: 4, invalid: 1, create: 2, update: 1, skip: 1 });
    expect(counts(report({ dry_run: false, created: 7, updated: 0, skipped: 3 }))).toMatchObject({
      create: 7,
      update: 0,
      skip: 3,
    });
  });

  test("all_or_nothing writes nothing while a row is wrong", () => {
    expect(committable(report(), "valid_only")).toBe(3);
    expect(committable(report(), "all_or_nothing")).toBe(0);
    expect(blockedNote(report(), "all_or_nothing")).toContain("1 baris salah");
    expect(blockedNote(report({ valid_rows: 5, errors: [] }), "valid_only")).toBeNull();
  });

  test("errors group by row in file order", () => {
    const grouped = errorsByRow([
      { row: 9, column: "nama", code: "required", message: "a" },
      { row: 3, column: "nomor hp", code: "x", message: "b" },
      { row: 9, column: "batas kasbon", code: "y", message: "c" },
    ]);
    expect(grouped.map((g) => [g.row, g.items.length])).toEqual([
      [3, 1],
      [9, 2],
    ]);
  });

  test("files", () => {
    expect(fileProblem(null)).not.toBeNull();
    expect(fileProblem({ name: "a.pdf", size: 10 })).not.toBeNull();
    expect(fileProblem({ name: "a.xlsx", size: 3 * 1024 * 1024 })).not.toBeNull();
    expect(fileProblem({ name: "Pelanggan.CSV", size: 1024 })).toBeNull();
    expect(fileSize(1536 * 1024)).toBe("1,5 MB");
  });

  test("the result line", () => {
    expect(resultLine(report({ committed: false }))).toBe("Tidak ada yang disimpan.");
    expect(resultLine(report({ committed: true, dry_run: false }))).toContain("2 pelanggan baru");
  });
});
