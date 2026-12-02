import { cpSync, existsSync, mkdirSync, readdirSync, rmSync } from 'node:fs';
import { execSync } from 'node:child_process';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const webDist = path.join(root, 'web', 'dist');
const serverDist = path.join(root, 'server', 'internal', 'assets', 'dist');

console.log('Building frontend assets...');
execSync('pnpm --dir web build', { cwd: root, stdio: 'inherit' });

mkdirSync(serverDist, { recursive: true });
for (const entry of readdirSync(serverDist)) {
  if (entry === '.gitkeep') continue;
  rmSync(path.join(serverDist, entry), { recursive: true, force: true });
}

if (!existsSync(webDist)) {
  throw new Error(`Missing frontend build output at ${webDist}`);
}

cpSync(webDist, serverDist, { recursive: true });
console.log(`Embedded web assets into ${path.relative(root, serverDist)}`);
