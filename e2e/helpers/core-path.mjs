/**
 * Resolve the core checkout for browser preview helpers.
 *
 * `run-e2e.sh` exports `E2E_CORE_DIR`; direct invocations of a helper may set
 * the canonical `CORE_DIR` instead. Accept either so the preview server works
 * whether it is launched by the runner or by hand.
 *
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {string}
 */
export function resolveCoreDir(env = process.env) {
  const core = env.E2E_CORE_DIR || env.CORE_DIR;
  if (!core) {
    throw new Error('Run through run-e2e.sh (E2E_CORE_DIR) or set CORE_DIR');
  }
  return core;
}
