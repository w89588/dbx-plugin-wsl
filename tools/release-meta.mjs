#!/usr/bin/env node
/**
 * 生成 DBX 官方商店发布所需的元数据（v1）。
 *
 * 输入：
 *   - 已由 `dbx-plugin package .` 生成的未签名候选包与 artifact.json；
 *   - manifest.json（id/version/publisher/name/permissions 必须与包内一致）。
 *
 * 输出：
 *   dist/release-candidates.json      —— GitHub Release 资产（作者发布用）
 *   dist/store/candidates/<id>.json   —— 提交到 t8y2/dbx-store 的 candidate
 *   dist/store/publishers/<id>.json   —— 首次提交的 publisher record
 *
 * 用法（在插件根目录）：
 *   node tools/release-meta.mjs \
 *     --package dist/com.dbx.wsl-0.1.0-windows-x64.dbxp \
 *     --repo w89588/dbx-plugin-wsl \
 *     --tag v0.1.0 \
 *     --publisher w89588
 *
 * 约束（来自 t8y2/dbx-store/CONTRIBUTING.md 与 schemas/plugin-candidate.schema.json）：
 *   - 所有 URL 必须是 HTTPS，指向不可变的版本化 Release 资产；
 *   - sha256/size 必须与未签名候选包字节完全一致；
 *   - manifest 的 id/version/publisher 必须与 candidate 相同；
 *   - 不得包含 signature.json 或 signingKeyId。
 */
import { createHash } from 'node:crypto';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import assert from 'node:assert/strict';
import { basename, dirname, join, resolve } from 'node:path';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');

function parseArgs(argv) {
  const out = {};
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (!arg.startsWith('--')) continue;
    const key = arg.slice(2);
    const value = argv[i + 1] && !argv[i + 1].startsWith('--') ? argv[++i] : 'true';
    out[key] = value;
  }
  return out;
}

const args = parseArgs(process.argv.slice(2));
const manifest = JSON.parse(readFileSync(join(root, 'manifest.json'), 'utf8'));
const repo = args.repo || new URL(manifest.source).pathname.slice(1);
const tag = args.tag || `v${manifest.version}`;
const publisher = args.publisher || manifest.publisher;
const license = args.license || 'Apache-2.0';
const target = args.target || 'windows-x64';
const outDir = resolve(args.out || join(root, 'dist'));

const stem = `${manifest.id}-${manifest.version}-${target}`;
const pkgPath = resolve(args.package || join(root, 'dist', stem + '.dbxp'));
assert.equal(target, 'windows-x64', 'This plugin only ships windows-x64');
assert.equal(tag, 'v' + manifest.version, 'Release tag does not match manifest version');
assert.equal(basename(pkgPath), stem + '.dbxp', 'Package name does not match current plugin version and target');

if (!/^[a-z0-9][a-z0-9._-]*$/.test(manifest.id)) throw new Error(`非法插件 id: ${manifest.id}`);
if (!/^[a-z0-9][a-z0-9._-]*$/.test(publisher)) throw new Error(`非法 publisher: ${publisher}`);
if (manifest.publisher !== publisher) throw new Error(`manifest.publisher(${manifest.publisher}) 与 --publisher(${publisher}) 不一致`);

const bytes = readFileSync(pkgPath);
const sha256 = createHash('sha256').update(bytes).digest('hex');
const size = bytes.length;
const artifact = JSON.parse(readFileSync(join(dirname(pkgPath), stem + '.artifact.json'), 'utf8'));
assert.equal(artifact.target, target);
assert.equal(artifact.size, size, 'Artifact size mismatch');
assert.equal(artifact.sha256, sha256, 'Artifact SHA-256 mismatch');
const packaged = JSON.parse(execFileSync(process.env.PYTHON || 'python', ['-c',
  'import json,sys,zipfile; z=zipfile.ZipFile(sys.argv[1]); assert z.testzip() is None and "signature.json" not in z.namelist(); print(json.dumps(json.loads(z.read("manifest.json"))))',
  pkgPath], {encoding:'utf8',windowsHide:true}));
for (const key of ['id', 'version', 'publisher', 'name', 'permissions']) {
  assert.deepEqual(packaged[key], manifest[key], 'Package manifest mismatch: ' + key);
}
const pkgName = basename(pkgPath);
const baseUrl = `https://github.com/${repo}/releases/download/${tag}`;
const rawUrl = `https://raw.githubusercontent.com/${repo}/${tag}`;
const description = (args.description || manifest.description || '').trim();
const name = manifest.name;

const releaseCandidates = {
  plugin: {
    id: manifest.id,
    name,
    description,
    publisher: manifest.publisher,
    version: manifest.version,
    permissions: manifest.permissions || [],
  },
  artifacts: [{ target, url: `${baseUrl}/${pkgName}`, sha256, size }],
};

const candidate = {
  schemaVersion: 1,
  id: manifest.id,
  publisher: manifest.publisher,
  version: manifest.version,
  name,
  description,
  icon: `${rawUrl}/${manifest.icon || 'assets/plugin.svg'}`,
  tags: ['wsl', 'containers', 'windows', 'devops'],
  permissions: manifest.permissions || [],
  source: `https://github.com/${repo}/tree/${tag}`,
  homepage: `https://github.com/${repo}`,
  license,
  releaseNotes: readFileSync(join(root, 'RELEASE_NOTES.md'), 'utf8').trim(),
  localizations: {
    'zh-CN': {
      name: 'WSL 管理器',
      description: '在 DBX 中可视化管理 WSL 发行版（wsl）与 WSL 容器（wslc），支持注册表凭据与镜像管理。',
    },
  },
  targets: [{ target, url: `${baseUrl}/${pkgName}`, sha256, size }],
};

const publisherRecord = { id: publisher, name: publisher, status: 'unverified' };

function writeJson(path, value) {
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, JSON.stringify(value, null, 2) + '\n', 'utf8');
  console.log(`written ${path}`);
}

writeJson(join(outDir, 'release-candidates.json'), releaseCandidates);
// Updates preserve the store's existing publisher and localized listing fields.
const {schemaVersion, id, version, source, releaseNotes, targets} = candidate;
const update = args.update === 'true';
writeJson(join(outDir, 'store', 'candidates', id + '.json'), update
  ? {schemaVersion, id, publisher, version, source, releaseNotes, targets}
  : candidate);
if (!update) writeJson(join(outDir, 'store', 'publishers', publisher + '.json'), publisherRecord);

console.log(JSON.stringify({ package: pkgName, target, sha256, size, tag }, null, 2));
