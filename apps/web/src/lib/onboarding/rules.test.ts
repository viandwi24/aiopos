import { describe, expect, test } from "bun:test";
import {
  contactKind,
  guessZone,
  isPhone,
  otpDigits,
  otpError,
  outletCodeError,
  outletCodeInput,
  registerBody,
  resendLeft,
  serverFieldErrors,
  suggestOutletCode,
  validateBusiness,
  validateRegister,
} from "./rules.js";

describe("contact: the same shapes the server's ParsePhone and ParseEmail accept", () => {
  test("Indonesian mobile numbers in common spellings", () => {
    for (const ok of ["081234567890", "+62 812-3456-7890", "62812345678", "0812 3456 789"])
      expect(isPhone(ok)).toBe(true);
  });

  test("landlines, foreign numbers and letters are refused", () => {
    for (const bad of ["0211234567", "+1 415 555 0100", "0812abc4567", "12345", "08123"])
      expect(isPhone(bad)).toBe(false);
  });

  test("kind follows the @", () => {
    expect(contactKind("nama@usaha.id")).toBe("email");
    expect(contactKind("nama@usaha")).toBeNull();
    expect(contactKind("081234567890")).toBe("phone");
    expect(contactKind("halo")).toBeNull();
  });
});

describe("register form", () => {
  const good = {
    fullName: "Sari Dewi",
    contact: "081234567890",
    password: "rahasia123",
  };

  test("a good form has no errors and sends the phone as phone", () => {
    expect(validateRegister(good)).toEqual({});
    expect(registerBody(good)).toEqual({
      full_name: "Sari Dewi",
      password: "rahasia123",
      phone: "081234567890",
    });
  });

  test("an email goes in email, never in phone", () => {
    expect(registerBody({ ...good, contact: " sari@usaha.id " })).toEqual({
      full_name: "Sari Dewi",
      password: "rahasia123",
      email: "sari@usaha.id",
    });
  });

  test("short name, bad contact, short password and a mismatch are each named", () => {
    expect(Object.keys(validateRegister({ fullName: "S", contact: "x", password: "pendek" })).sort()).toEqual(
      ["contact", "fullName", "password"],
    );
  });

  test("a password of 8 characters is enough, counted as characters not bytes", () => {
    expect(validateRegister({ ...good, password: "ééééééé1" })).toEqual({});
  });
});

describe("code box", () => {
  test("keeps six digits of a paste", () => {
    expect(otpDigits(" 482-913 7")).toBe("482913");
  });

  test("six digits are a code, anything else is not", () => {
    expect(otpError("482913")).toBeUndefined();
    expect(otpError("48291")).toBeDefined();
  });

  test("resend waits 60 seconds from the last send", () => {
    expect(resendLeft(0, 0)).toBe(60);
    expect(resendLeft(0, 59_001)).toBe(1);
    expect(resendLeft(0, 60_000)).toBe(0);
    expect(resendLeft(0, 120_000)).toBe(0);
  });
});

describe("outlet code", () => {
  test("a first guess from the name, always 2 to 5 capitals", () => {
    expect(suggestOutletCode("Kemang")).toBe("KMN");
    expect(suggestOutletCode("Kemang Raya")).toBe("KR");
    expect(suggestOutletCode("Café Ubud")).toBe("CU");
    expect(suggestOutletCode("Aeo")).toBe("AEO");
    expect(suggestOutletCode("a")).toBe("");
    for (const name of ["Kemang", "Jl. Sudirman 12", "Pasar Baru Lantai Dua Blok C Nomor 9"]) {
      expect(outletCodeError(suggestOutletCode(name))).toBeUndefined();
    }
  });

  test("typing keeps capitals only, at most five", () => {
    expect(outletCodeInput("kmg-12xyzab")).toBe("KMGXY");
  });

  test("the server's pattern ^[A-Z]{2,5}$", () => {
    expect(outletCodeError("KMG")).toBeUndefined();
    expect(outletCodeError("K")).toBeDefined();
    expect(outletCodeError("KMGXYZ")).toBeDefined();
    expect(outletCodeError("km")).toBeDefined();
  });
});

describe("business form", () => {
  test("only the name and the type are needed", () => {
    expect(validateBusiness({ name: "Kopi Senja", type: "fnb", timezone: "Asia/Jakarta" })).toEqual({});
    expect(Object.keys(validateBusiness({ name: " ", type: "", timezone: "Asia/Jakarta" })).sort()).toEqual([
      "name",
      "type",
    ]);
  });

  test("the device zone is used when it is an Indonesian one", () => {
    expect(guessZone("Asia/Makassar")).toBe("Asia/Makassar");
    expect(guessZone("Europe/Berlin")).toBe("Asia/Jakarta");
    expect(guessZone(undefined)).toBe("Asia/Jakarta");
  });
});

describe("server field errors", () => {
  test("named fields go under their inputs, the rest is kept", () => {
    const problem = {
      status: 422,
      code: "validation_failed",
      fields: [
        { field: "outlet.code", code: "invalid", message: "Kode salah." },
        { field: "timezone", code: "invalid", message: "Zona salah." },
      ],
    };
    expect(serverFieldErrors(problem, { "outlet.code": "outletCode" } as const)).toEqual({
      fields: { outletCode: "Kode salah." },
      rest: ["Zona salah."],
    });
  });
});
