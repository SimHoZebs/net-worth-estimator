import { expect, test } from "bun:test";
import { page } from "./pages";

test("auth feedback stays mounted while empty and announces server errors assertively", () => {
  const empty = page("/sign-in", "");
  expect(empty).toContain('id="feedback"');
  expect(empty).toContain('role="status"');
  expect(empty).toContain('aria-live="polite"');
  const error = page("/sign-in", "", "Invalid <credentials>");
  expect(error).toContain('role="alert"');
  expect(error).toContain('aria-live="assertive"');
  expect(error).toContain("Invalid &lt;credentials&gt;");
  expect(error).not.toContain("<credentials>");
});
