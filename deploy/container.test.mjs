import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { existsSync } from "node:fs";
import { randomUUID } from "node:crypto";
import { promisify } from "node:util";
import test from "node:test";

const run = promisify(execFile);
const image = process.env.DEPLOYMENT_TEST_IMAGE;
if (process.env.REQUIRE_DEPLOYMENT_TEST_IMAGE === "1") assert.ok(image, "REQUIRE_DEPLOYMENT_TEST_IMAGE=1 but DEPLOYMENT_TEST_IMAGE is not set; build the deployment image and supply it");

test("API image supports non-root command overrides, explicit setup, schema-only boot, and probes on a provider port", { skip: image ? false : "DEPLOYMENT_TEST_IMAGE is not set; skipping image test (set REQUIRE_DEPLOYMENT_TEST_IMAGE=1 to make a missing image fail)" }, async (t) => {
  const { stdout } = await run("docker", ["image", "inspect", image]);
  const config = JSON.parse(stdout)[0].Config;
  assert.equal(config.User, "app:app");
  assert.deepEqual(config.Cmd, ["/app/server"]);
  assert.ok(!config.Entrypoint || config.Entrypoint.length === 0);
  assert.match(config.Healthcheck.Test[1], /\$\{PORT\}\/readyz/);
  const name = `waypoint-deployment-test-${randomUUID()}`;
  const fixture = `
set -eu
test "$(id -u)" = 10001
test -d "$HOME/.ssh"
test "$(stat -c %a "$HOME/.ssh")" = 700
test -x /app/refreshmodel
test -x /app/migrate.sh
${existsSync(new URL("./pending-migration.sh", import.meta.url)) ? "test -x /app/pending-migration.sh" : "test ! -e /app/pending-migration.sh"}
mkdir -p /tmp/provider/.well-known
cat > /tmp/provider/.well-known/openid-configuration <<'JSON'
{"issuer":"http://127.0.0.1:18000","authorization_endpoint":"http://127.0.0.1:18000/authorize","token_endpoint":"http://127.0.0.1:18000/token","jwks_uri":"http://127.0.0.1:18000/jwks","introspection_endpoint":"http://127.0.0.1:18000/introspect","backchannel_logout_supported":true}
JSON
busybox-extras httpd -p 18000 -h /tmp/provider
/app/setupdb --db /tmp/explicit-setup.db
/app/setupdb --db /tmp/explicit-setup.db
/app/authzctl --setup --db "$NET_WORTH_ESTIMATOR_AUTHZ_DB" --issuer "$NET_WORTH_ESTIMATOR_AUTH_ISSUER" --guest "$NET_WORTH_ESTIMATOR_GUEST_SUBJECT"
test ! -f "$NET_WORTH_ESTIMATOR_DB"
exec /app/api-boot.sh
`;
  await run("docker", [
    "run", "--detach", "--network", "none", "--name", name,
    "--env", "PORT=10000",
    "--env", "NET_WORTH_ESTIMATOR_AUTH_ISSUER=http://127.0.0.1:18000",
    "--env", "NET_WORTH_ESTIMATOR_AUTH_CLIENT_ID=fixture",
    "--env", "NET_WORTH_ESTIMATOR_AUTH_CLIENT_SECRET=fixture-secret",
    "--env", "NET_WORTH_ESTIMATOR_PUBLIC_URL=http://localhost:8080",
    "--env", "NET_WORTH_ESTIMATOR_GUEST_SUBJECT=disposable-guest",
    "--env", "NET_WORTH_ESTIMATOR_AUTHZ_DB=/tmp/authorization.db",
    "--env", "NET_WORTH_ESTIMATOR_PROXY_SECRET=0123456789abcdef0123456789abcdef",
    image, "/bin/sh", "-c", fixture,
  ]);
  t.after(async () => {
    await run("docker", ["rm", "--force", name]).catch(() => {});
  });
  let ready = false;
  for (let attempt = 0; attempt < 40; attempt++) {
    try {
      const { stdout } = await run("docker", ["exec", name, "/bin/sh", "-c", config.Healthcheck.Test[1]]);
      assert.equal(stdout, "ok");
      ready = true;
      break;
    } catch {
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
  }
  const logs = await run("docker", ["logs", name]);
  assert.ok(ready, `API did not become ready: ${logs.stdout}\n${logs.stderr}`);
  const users = await run("docker", ["exec", name, "/bin/sh", "-c", 'sqlite3 "$NET_WORTH_ESTIMATOR_DB" "SELECT COUNT(*) FROM users;"']);
  assert.equal(users.stdout.trim(), "0", "Boot must not provision the configured guest before authorized access");
  const denied = await run("docker", ["exec", name, "wget", "--server-response", "-O", "/dev/null", "http://127.0.0.1:10000/v1/auth/session"])
    .then(() => "unexpected success", (error) => error.stderr);
  assert.match(denied, /403 Forbidden/);
});
