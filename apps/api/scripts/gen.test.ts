import { expect, test } from "bun:test";
import { renderUnimplemented, serverInterfaceMethods } from "./gen";

const sample = `package gen

// ServerInterface represents all server handlers.
type ServerInterface interface {
	// (POST /auth/login)
	PostAuthLogin(w http.ResponseWriter, r *http.Request)
	// (GET /products)
	GetProducts(w http.ResponseWriter, r *http.Request, params GetProductsParams)
	GetThing(w http.ResponseWriter, r *http.Request, id openapi_types.UUID)
}
`;

test("reads every ServerInterface method with its parameters", () => {
  const m = serverInterfaceMethods(sample);
  expect(m.map((x) => x.name)).toEqual(["PostAuthLogin", "GetProducts", "GetThing"]);
  expect(m[1].params).toBe("w http.ResponseWriter, r *http.Request, params GetProductsParams");
});

test("stubs answer 501 and import the UUID type only when used", () => {
  const withUuid = renderUnimplemented(serverInterfaceMethods(sample));
  expect(withUuid).toContain("func (Unimplemented) GetThing(");
  expect(withUuid).toContain("httpx.WriteProblem(w, r, apperr.ErrNotImplemented)");
  expect(withUuid).toContain("openapi_types");

  const without = renderUnimplemented(serverInterfaceMethods(sample.replace(/\n\tGetThing.*/, "")));
  expect(without).not.toContain("openapi_types");
});

test("fails loudly when the generated file has no ServerInterface", () => {
  expect(() => serverInterfaceMethods("package gen")).toThrow();
});
