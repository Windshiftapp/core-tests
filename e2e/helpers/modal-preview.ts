import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

export async function modalPreview(fixture = 'modal-flow') {
  const child = spawn(
    process.execPath,
    [fileURLToPath(new URL('./modal-preview-server.mjs', import.meta.url))],
    {
      env: { ...process.env, COMPONENT_FIXTURE: fixture },
      stdio: ['ignore', 'pipe', 'pipe'],
    }
  );
  let output = '';
  const url = await new Promise<string>((resolve, reject) => {
    child.stdout.on('data', (data) => {
      output += data;
      const match = output.match(/MODAL_PREVIEW_URL=(\S+)/);
      if (match) resolve(match[1]);
    });
    child.stderr.on('data', (data) => {
      output += data;
      process.stderr.write(data);
    });
    child.once('error', reject);
    child.once('exit', (code) => reject(new Error(`Modal preview exited ${code}: ${output}`)));
  });
  return {
    url,
    close: () =>
      new Promise<void>((resolve) => {
        if (child.exitCode !== null || child.signalCode !== null) {
          resolve();
          return;
        }
        child.once('exit', () => resolve());
        child.kill('SIGTERM');
      }),
  };
}
