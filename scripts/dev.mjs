import { spawn } from 'node:child_process';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const extraArgs = process.argv.slice(2);
const serverArgs = ['run', './cmd/deskclub', '--addr', '127.0.0.1:7788', ...(extraArgs.length ? extraArgs : ['--demo'])];

const backend = spawn('go', serverArgs, {
  cwd: path.join(root, 'server'),
  stdio: 'inherit',
});

const frontend = spawn('pnpm', ['--dir', 'web', 'dev'], {
  cwd: root,
  stdio: 'inherit',
});

let shuttingDown = false;
function shutdown(signal) {
  if (shuttingDown) return;
  shuttingDown = true;
  backend.kill(signal);
  frontend.kill(signal);
}

process.on('SIGINT', () => shutdown('SIGINT'));
process.on('SIGTERM', () => shutdown('SIGTERM'));

backend.on('exit', (code) => {
  if (!shuttingDown) {
    shutdown('SIGTERM');
    process.exit(code ?? 0);
  }
});

frontend.on('exit', (code) => {
  if (!shuttingDown) {
    shutdown('SIGTERM');
    process.exit(code ?? 0);
  }
});
