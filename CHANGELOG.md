## [v0.3.0] - 2027-01-01

[Full Changelog](https://github.com/mohammed-io/gitlayers.git/compare/v0.2.1...v0.3.0)

### Added
- readable project links, wait_for_review for agents, and a rewritten handbook [skip ci] ([582035e](https://github.com/mohammed-io/gitlayers.git/commit/582035e3c0ba8399fa751c64cc4406902be10423))


## [v0.2.1] - 2026-12-31

[Full Changelog](https://github.com/mohammed-io/gitlayers.git/compare/v0.2.0...v0.2.1)

### Added
- review on your phone over Cloudflare or Tailscale, and no agent processes left after quitting [skip ci] ([0bc87bf](https://github.com/mohammed-io/gitlayers.git/commit/0bc87bf6316c50ff8a3467e81fbe13fb99be926b))

### Changed
- hook, pull request reviews and contributing notes in the README [skip ci] ([a15e1e8](https://github.com/mohammed-io/gitlayers.git/commit/a15e1e89fc680e85a0037660aced2f20db9249ad))


## [v0.2.0] - 2026-12-30

[Full Changelog](https://github.com/mohammed-io/gitlayers.git/compare/v0.1.2...v0.2.0)

### Added
- app icon, AGPL-3.0 license and make setup [skip ci] ([6f60f81](https://github.com/mohammed-io/gitlayers.git/commit/6f60f813f1489107556abb826102890772b3fc64))
- rename letsreview to gitlayers, with a new icon; MCP accepts claude ([93affb7](https://github.com/mohammed-io/gitlayers.git/commit/93affb7146008f2ba6f253e3e84e04f497d0ef0b))
- layer checks, plain-language prompts, and Laravel-backed server and store ([e9c118a](https://github.com/mohammed-io/gitlayers.git/commit/e9c118a051d434c968e29da749f43173d8856ff5))

### Fixed
- quit at once and cleanly, with a shutdown screen ([bfca636](https://github.com/mohammed-io/gitlayers.git/commit/bfca6368ead6f81fb6751fd8476cea6c7e4a9003))

### Changed
- drop the macOS desktop job ([fc9131f](https://github.com/mohammed-io/gitlayers.git/commit/fc9131f43c4b162496d308d199321a199fac8048))
- databases from v0.0.7 and earlier are no longer upgraded; the old file is kept and a new one started ([dccac52](https://github.com/mohammed-io/gitlayers.git/commit/dccac523d1e664af77e3fddc4498bbacc3f2887b))


## [v0.1.2] - 2026-12-28

[Full Changelog](https://github.com/mohammed-io/letsreview/compare/v0.1.1...v0.1.2)

### Added
- report the review in the terminal; run the dependency check with security ([7a9e125](https://github.com/mohammed-io/letsreview/commit/7a9e125b32e10cad2438a5cc0b0e873375ac79de))
- upgrade databases from v0.0.7 and earlier automatically ([1fd852b](https://github.com/mohammed-io/letsreview/commit/1fd852be7b4c4b87875bebc5fbe3eb8aea0ea6ed))

### Changed
- run tests only, no builds or published binaries ([cd14710](https://github.com/mohammed-io/letsreview/commit/cd1471024b1a4112df645e4dea7899c9b79b0646))


## [v0.1.1] - 2026-12-28

[Full Changelog](https://github.com/mohammed-io/letsreview/compare/v0.1.0...v0.1.1)

### Added
- spot supply-chain attacks and ask people only high-risk questions ([44b3a0f](https://github.com/mohammed-io/letsreview/commit/44b3a0f1dc63f3fd2df63827684890a038a85afa))
- open the native window with `letsreview app` ([2aab41c](https://github.com/mohammed-io/letsreview/commit/2aab41c2f04193b7d324f3c0237be27bb242e8f8))


## [v0.1.0] - 2026-12-27

[Full Changelog](https://github.com/mohammed-io/letsreview/compare/v0.0.7...v0.1.0)

### Added
- LetsReview app name, full menu bar, Cmd+, settings ([76845a0](https://github.com/mohammed-io/letsreview/commit/76845a0a76606c447aa0145c963eef9083fd829e))
- add letsreview desktop native window ([2c636c9](https://github.com/mohammed-io/letsreview/commit/2c636c9feadd90825562e4eba3e520cc314bc6c3))
- stage the full describe context for readable harnesses ([1f3557f](https://github.com/mohammed-io/letsreview/commit/1f3557f30cc217c95facbcaf4cd88cb8cb20ea0f))
- run one-shot programs through Laravel's process package ([18034e6](https://github.com/mohammed-io/letsreview/commit/18034e6e11a378464da98f26874d86c70b116b5e))
- the Laravel application logs through the process logger ([6e56602](https://github.com/mohammed-io/letsreview/commit/6e5660290791c2a4c011e18778ab4fd228e07b6a))
- default to letsreview-v2.db and synchronous=NORMAL ([a6c0095](https://github.com/mohammed-io/letsreview/commit/a6c009527a8ade7002bb1ed333a06f25acc5b33f))
- serve routes through Laravel for Go's router ([193f5ce](https://github.com/mohammed-io/letsreview/commit/193f5ce8bad2dfb477111cdbe0a81173ad48871e))
- migrate the schema with Laravel's SQLite driver and migrator ([d412dde](https://github.com/mohammed-io/letsreview/commit/d412dde2c0c2e2db59df2dda020f5edb4dae0464))

### Fixed
- refuse a tail retry while a run is still launching; make cancel tests portable ([a283cf4](https://github.com/mohammed-io/letsreview/commit/a283cf41a6de95be0ba04a5640de6069fb75915d))
- read pass state under the lock on early retry returns ([ab80064](https://github.com/mohammed-io/letsreview/commit/ab8006481a980046a5f27a0d0a2f2dac4925a961))
- do not spin the generation mark before a run starts ([3a8d742](https://github.com/mohammed-io/letsreview/commit/3a8d7423a70ecf09d03028904bb091db8354e410))
- keep claude prompts inside the context budget ([d3936f9](https://github.com/mohammed-io/letsreview/commit/d3936f9239a72c6dcc926b574f6d5ec2cf75d007))
- update pinned README install version on release ([8c3e155](https://github.com/mohammed-io/letsreview/commit/8c3e15568a46c14e3766814a42cff8139594bde1))
- lift Laravel's default request size limits ([a56d01f](https://github.com/mohammed-io/letsreview/commit/a56d01f4e012bd9683dab4a086470d7fa0d90047))

### Changed
- use octal printf escapes so the test runs under dash ([c5d35ae](https://github.com/mohammed-io/letsreview/commit/c5d35aecf379ed37108fb720f5caed07ff0cc17e))
- accept an already-starting answer on reopen ([e026e1b](https://github.com/mohammed-io/letsreview/commit/e026e1b279a665849be86f850382fcbf3d0f7e6c))
- one-shot git and gh calls run through Laravel's process package ([c02a427](https://github.com/mohammed-io/letsreview/commit/c02a427c4471898d44bf5a3cc490820ddc506ef1))
- wait for each concurrent pass before asserting it completed ([e199ea8](https://github.com/mohammed-io/letsreview/commit/e199ea86b79282c6d6072712c77078a6cbdfda68))
- upgrade go.laravel.com to v0.7.0 ([3270b4f](https://github.com/mohammed-io/letsreview/commit/3270b4ff290d49857bceaa707f31c022dea377c6))
- logging and guard placement after the Laravel moves ([84fe4fd](https://github.com/mohammed-io/letsreview/commit/84fe4fdddc46ba5aa0fbfd1f2bb1d6d8f883109d))
- the Host/Origin guard is Laravel global middleware ([7ba2b59](https://github.com/mohammed-io/letsreview/commit/7ba2b59c1dc74ecadb15ff1ccfa0aea9e3727f1b))
- direct coverage for maintenance, gating and delivery methods ([87964e7](https://github.com/mohammed-io/letsreview/commit/87964e784226732ef00fb46ec75e66b0e7c617eb))
- every SQL statement goes through the store ([36b0fec](https://github.com/mohammed-io/letsreview/commit/36b0fec045c92a2a847fc6cb9d988bc68f31c981))
- own the server's remaining SQL behind typed methods ([6ca022d](https://github.com/mohammed-io/letsreview/commit/6ca022dc8db6e2adb7173aac2acca30662c4609f))
- review sessions, comments, events and submissions on Laravel's db ([54fac43](https://github.com/mohammed-io/letsreview/commit/54fac43d128670fbf2b94397362f3efe4f400729))
- diagram queries on Laravel's db ([d373914](https://github.com/mohammed-io/letsreview/commit/d373914a74fb99dbafb11cb64144405c541343bf))
- pass lifecycle queries on Laravel's db ([62be7f6](https://github.com/mohammed-io/letsreview/commit/62be7f609107200d5fa0f08757de5ad2c5160a36))
- review canvas and pass input captures on Laravel's db ([fe2fa77](https://github.com/mohammed-io/letsreview/commit/fe2fa77a58a3a11ac8cb7c1999853d2ebafe7d91))
- pass logs, ACP sessions and hunk outcomes on Laravel's db ([c4787d7](https://github.com/mohammed-io/letsreview/commit/c4787d77efcc45cec66ce8e0db95f3bf64a54f5f))
- run queries and state transitions on Laravel's db ([5b7c141](https://github.com/mohammed-io/letsreview/commit/5b7c1410243d1d4d413ea61498f52d5b7c618f9c))
- branch, artifact and batch queries on Laravel's db ([6919c39](https://github.com/mohammed-io/letsreview/commit/6919c399893b62f298ffb247665f828e18b28bde))
- run project queries through Laravel's db package ([e07837a](https://github.com/mohammed-io/letsreview/commit/e07837a384340c848cd72190986c816b22dc8b94))
- default database is letsreview-v2.db; handler convention ([81367ec](https://github.com/mohammed-io/letsreview/commit/81367ec2ee96440831e73c4c723415607b5600e1))
- widen the harness probe budget for the healthy-setup check ([7d46cd5](https://github.com/mohammed-io/letsreview/commit/7d46cd5adb217c5b7dc3bef1531f35dc2ad910dc))
- handlers are Laravel handlers returning *web.Response ([7963401](https://github.com/mohammed-io/letsreview/commit/7963401ed038515f5c45197f4684069897f91822))
- describe the Laravel-backed store and router, Go 1.27 requirement ([596dc7c](https://github.com/mohammed-io/letsreview/commit/596dc7c88531d7a43b11000bb7b1d7a121c17202))
- register HTTP routes on the Laravel router ([4257b98](https://github.com/mohammed-io/letsreview/commit/4257b98bae061cfdf350616b585892d87093816c))

<details>
<summary>Other</summary>

- Merge branch 'wails-desktop' into review-canvas ([c6cf7a7](https://github.com/mohammed-io/letsreview/commit/c6cf7a7a7118176a18a44426ca034c6b7f1adcc7))
- Merge branch 'main' into review-canvas ([365f3b9](https://github.com/mohammed-io/letsreview/commit/365f3b9b5e91e6672b8d1dec44612367a1c97839))
- Merge branch 'laravel-port' into review-canvas ([10b59bc](https://github.com/mohammed-io/letsreview/commit/10b59bc6482465ab2b3cef701f77b141df8d4235))

</details>


## [v0.0.7] - 2026-12-27

[Full Changelog](https://github.com/mohammed-io/letsreview/compare/v0.0.6...v0.0.7)

### Fixed
- pin test repos to main branch for CI ([0d795b2](https://github.com/mohammed-io/letsreview/commit/0d795b2e4bdee9d8e403433fbdb4e3fb6ca302cc))


## [v0.0.6] - 2026-12-27

[Full Changelog](https://github.com/mohammed-io/letsreview/compare/v0.0.5...v0.0.6)

### Added
- run every model step through the shared batch runner ([311a7ad](https://github.com/mohammed-io/letsreview/commit/311a7adcee64c5b436c677ffcf3aabbc481a204a))
- review canvas, PR workspace, model settings and resumable pipeline ([c664459](https://github.com/mohammed-io/letsreview/commit/c6644590be47a17b9ae8794185438a80faa2bb57))
- add provider settings page with ACP harness setup status ([e3fe243](https://github.com/mohammed-io/letsreview/commit/e3fe243d16ec82df71a0dcc35e749f07e6c20ce4))
- add Claude Code ACP adapter support ([4f8eaaf](https://github.com/mohammed-io/letsreview/commit/4f8eaafa5eed51848e236d59a8d3f25097b12b12))
- content-bearing index, hunk test flags, MCP/WAL pipeline and benchmark data ([1bb7973](https://github.com/mohammed-io/letsreview/commit/1bb7973e7b0dad909e1f69257784ec95eddbe3c6))
- per-layer JSONL analysis inputs; restore proven policy head ([d38b9ad](https://github.com/mohammed-io/letsreview/commit/d38b9ad339405f01c4ae3e12bbc189cf690dd487))
- host-owned Additional changes catch-all (QALAMIO-74) ([c6b27d6](https://github.com/mohammed-io/letsreview/commit/c6b27d6b2f66c7afee7c0c2f7d68e9aa138b82c9))
- scannable, navigable pipeline findings (QALAMIO-73) ([75f4cb9](https://github.com/mohammed-io/letsreview/commit/75f4cb906985d0ad0e2418076afbd72ca9fb84c6))
- structured candidate publication checks (QALAMIO-72) ([62a813f](https://github.com/mohammed-io/letsreview/commit/62a813f7257bbc269d9f7a379fcd0390fa75e163))
- security prompt as attacker-path publication rule (QALAMIO-71) ([bd7e65e](https://github.com/mohammed-io/letsreview/commit/bd7e65e19fe39ef55c48c9d41cb1345598e39eb2))
- findings require verified exact-line anchors (QALAMIO-75) ([d4e2e71](https://github.com/mohammed-io/letsreview/commit/d4e2e7197e54511923e501a7822ba13c09d0cba0))
- code-review prompt as publication-rule rubric (QALAMIO-70) ([80503bf](https://github.com/mohammed-io/letsreview/commit/80503bf59ca5e33ba8995ab2e85827c0692df796))
- per-harness prompt delivery modes (QALAMIO-61) ([74b6325](https://github.com/mohammed-io/letsreview/commit/74b63259d444d4ab5fdac139901676de3840e319))
- schema-first prompts + reviewed-vs-elided coverage counts (QALAMIO-62) ([dce48cc](https://github.com/mohammed-io/letsreview/commit/dce48cc085be7f0e160a26bbec379bca30860086))
- cap rendered diff lines at 120 characters (QALAMIO-64) ([c78b2cb](https://github.com/mohammed-io/letsreview/commit/c78b2cb1f521e052e1b41e28e741cdd6a5ff79b7))
- per-invocation input inspector (QALAMIO-65) ([32af9d3](https://github.com/mohammed-io/letsreview/commit/32af9d3484f2cd7213ef99ff1f20bd9e627a465f))
- layering tolerates wrong ids — omissions sweep to Additional changes ([bcbc7d4](https://github.com/mohammed-io/letsreview/commit/bcbc7d4a84a51e07be8e2afc50013fb908ea023b))
- live stdout streaming + graceful stop for harness passes ([613b76b](https://github.com/mohammed-io/letsreview/commit/613b76bdbace8cd0186d13289434d8e27afbd107))
- side-by-side (split) canvas diff view (QALAMIO-51) ([71293a4](https://github.com/mohammed-io/letsreview/commit/71293a4682c012fa91560be132cf2f67d07c4a59))
- diagrams as a fifth agent pass, parallel with summaries (QALAMIO-55) ([ece5d87](https://github.com/mohammed-io/letsreview/commit/ece5d8777cabe97ccef62e81dda65457f1eb57b1))
- project identity = path + branch; runs invalidated on commit change (QALAMIO-50) ([048a35a](https://github.com/mohammed-io/letsreview/commit/048a35aaa09084897c65dca6b76beec4b18f5dd5))
- pass content persists to and serves from SQLite (QALAMIO-54) ([c0d6b89](https://github.com/mohammed-io/letsreview/commit/c0d6b8976040884718f190796a090969498d08eb))
- strict-empty pass contract — unmarked empty outputs fail loudly (QALAMIO-53) ([5f19a56](https://github.com/mohammed-io/letsreview/commit/5f19a56ada9ebca520e0072b8042c2a70dc9ed2f))
- summaries rail scroll-sync + smooth file jumps; pass logs stream over pipeline SSE ([ad4b1de](https://github.com/mohammed-io/letsreview/commit/ad4b1de57672b7d9bfddd701190be8d401b014b3))
- pipeline log pane shows the pass error alongside captured output ([d5747e9](https://github.com/mohammed-io/letsreview/commit/d5747e95ea0c259b2f046ab2198fa6760f688517))
- CI-style per-pass agent logs — capture, DB storage, log endpoint, pipeline page ([63a8f8f](https://github.com/mohammed-io/letsreview/commit/63a8f8ff2a1073624a6db7aaf20dd6aa226d10b7))
- layer page regenerate affordances for empty summaries, diagrams, findings ([dfff602](https://github.com/mohammed-io/letsreview/commit/dfff6026672880c41002803be75645f07d860a6d))
- npm run mcp — MCP Inspector playground (UI + headless --cli) for the stdio server ([cd52cc3](https://github.com/mohammed-io/letsreview/commit/cd52cc3c20a82141c9b7c89b06dbd18c225ce109))
- npm run review wrapper + Open review anchor; dev proxy rewrites Origin/Referer past the CSRF guard ([e798c2e](https://github.com/mohammed-io/letsreview/commit/e798c2eeabefa7f37860c95650ed7dce24a16ba0))
- green check / red cross marks; harness failures name the config file that set them ([0639ebd](https://github.com/mohammed-io/letsreview/commit/0639ebd4663112978eca58d3babc7bc043f241b7))
- per-pass tables documented, nested second_opinion pairs; isolate mcp tests from real HOME ([48af6ea](https://github.com/mohammed-io/letsreview/commit/48af6eaf2d985c42e9b8531d71172e392369633b))
- localhost web hardening (host/origin guard, --allow-remote) + ops runbook ([118192a](https://github.com/mohammed-io/letsreview/commit/118192a9fee31a859f45cfa36f82959b401db337))
- doctor/status + slog, sse pipeline streaming ([1eeabe7](https://github.com/mohammed-io/letsreview/commit/1eeabe7e1aaaaa178ee82a11df08137ff0818b71))
- db safety net (flock, backups, version guard) + staleness surfacing ([74f5354](https://github.com/mohammed-io/letsreview/commit/74f5354c04bec30cb89cf5129821c51f49e6f632))
- run retention/prune + agent feedback loop with staleness ([21faeae](https://github.com/mohammed-io/letsreview/commit/21faeae357f74674af8d2d870dd0fee8c8fa6254))
- branch sweeper + mcp harness clarify on review start ([ecb58ab](https://github.com/mohammed-io/letsreview/commit/ecb58abc27be5031a5d93b91f7c38ba5a709e32e))
- mcp over http api; graceful shutdown + orphan recovery ([8d8098e](https://github.com/mohammed-io/letsreview/commit/8d8098e5cf9dc097232f0545380b2a3c1ccd647b))
- sqlite becomes source of truth; canvas highlight + DOM cutover ([b8484d8](https://github.com/mohammed-io/letsreview/commit/b8484d81805410548004613ff706c9ced25179ec))
- diagrams schema + letsreview init command ([aa53712](https://github.com/mohammed-io/letsreview/commit/aa53712efed8c0da5db9e565992d099725ec7ed3))
- reviews schema in store + TOML config with file>env precedence ([27626a5](https://github.com/mohammed-io/letsreview/commit/27626a51433644f8444cca569f43c69ddd23d648))
- pipeline_runs/branches schema + virtualized canvas diff viewer ([001c34e](https://github.com/mohammed-io/letsreview/commit/001c34e4d770a021fe404cf7150a82d4c38aa56f))
- sqlite store engine + CI matrix and version stamping ([ebfa6a5](https://github.com/mohammed-io/letsreview/commit/ebfa6a5a77e89681fd2a6cc6012c5e7261ed41d8))
- evidence-anchored candidates, corroboration, and pass independence ([d063ec5](https://github.com/mohammed-io/letsreview/commit/d063ec59820ba201c126035e3b6064d05a633e6e))
- snapshot-correct retries and run provenance ([8db3e7d](https://github.com/mohammed-io/letsreview/commit/8db3e7d3e0f6fc6371158dfa3141881215bd5691))
- Go-owned diff accounting and grouping enforcement ([f9917c0](https://github.com/mohammed-io/letsreview/commit/f9917c0cad329c3dbb520fced53d8aff4c20d5b7))
- trusted manifest envelope and strict response validation ([ccbb292](https://github.com/mohammed-io/letsreview/commit/ccbb292942cfc886a79406564fed68905f4c1782))
- enforce review-only execution and safe input staging ([e141315](https://github.com/mohammed-io/letsreview/commit/e1413158f225be81bc3cb97eb59e51a4d0336adb))
- hardened review prompts behind shared policy renderer ([35bdb94](https://github.com/mohammed-io/letsreview/commit/35bdb945b32b23ad4a8641ca7033fc7d114e976b))
- change-stack review UI with AI layering ([e020b57](https://github.com/mohammed-io/letsreview/commit/e020b57b89dab36bfd5683801a0ceb92614eda7b))
- React diff column with layer context, findings, and full keybindings ([6292037](https://github.com/mohammed-io/letsreview/commit/6292037c6bd9f8007b20b8eb7bde24674c38b58b))
- React SPA scaffold with vite pipeline, embedded dist, mock layers shell ([0486c06](https://github.com/mohammed-io/letsreview/commit/0486c06a0e77f0ef227ccb1d6ff261fa0a3313cb))
- production walkthrough prompt template with layer few-shot ([0f50b6d](https://github.com/mohammed-io/letsreview/commit/0f50b6dbc29117a0ff09dafa93caeb416c05ecfb))
- CodeRabbit layers rail with patch-level walkthrough and whole-diff scroll ([1f4ed1a](https://github.com/mohammed-io/letsreview/commit/1f4ed1a5c84ca684e88da8b0785298f100d6b0e6))
- browser opening is opt-in via --open, default silent ([914c604](https://github.com/mohammed-io/letsreview/commit/914c60423cd974a4780c712c1840d5e99d1cd163))
- unified canvas row model with findings and explanation cards ([43ad011](https://github.com/mohammed-io/letsreview/commit/43ad011b4c839b831909ea61f7af7f8cc0d3d0ca))
- mock from real ooom diff with scaffold generator ([95f4a03](https://github.com/mohammed-io/letsreview/commit/95f4a035acf881014162782792a5ad0ef5cd9435))
- real-diff mock fixtures via gitdiff parser generator ([d9e03a4](https://github.com/mohammed-io/letsreview/commit/d9e03a450e1fb284b613f37a279cb1f75c5ac68b))
- project rail, walkthrough header, category chips in mock mode ([8177da8](https://github.com/mohammed-io/letsreview/commit/8177da8a9f16afcdba4f0c92e3fc01389ded2d55))
- freeze walkthrough schema contract fixtures ([2c333a3](https://github.com/mohammed-io/letsreview/commit/2c333a32d904270aeea9f2fd7119beb90712e4e2))

### Fixed
- ship built web UI bundle for go install builds ([ebcdcd6](https://github.com/mohammed-io/letsreview/commit/ebcdcd617bbf989c493831f43395ffb3683caae0))
- restore the README screenshot ([be8a298](https://github.com/mohammed-io/letsreview/commit/be8a29839129eee229ecdd46a8a71d6267a75982))
- per-batch invocations for attach/stdin harnesses (opencode) ([5c61dae](https://github.com/mohammed-io/letsreview/commit/5c61dae7c0677648049a7d0d073103655d7c1924))
- responsive pipeline toolbar — file pager no longer squeezed ([af68078](https://github.com/mohammed-io/letsreview/commit/af68078a893a1941073bd1ff8a9ee13588ca5c5d))
- diff canvas fits container width (QALAMIO-63) ([d47b62c](https://github.com/mohammed-io/letsreview/commit/d47b62c7655a1778fc63389f7d1f94dd54a12e1f))
- source-first context budget, read-exception policy, partial outputs ([550df7c](https://github.com/mohammed-io/letsreview/commit/550df7cddf0679909d1cdbee02f8e085a84f51e9))
- track bootstrap.go — committed passes already reference promptPayload/withFileRefNotice ([8ec302c](https://github.com/mohammed-io/letsreview/commit/8ec302cfd97030cd3b6a350ac5606bea5ac69af7))
- attach scroll-sync after layer resolves; docs: SSE log event + rail scroll-sync ([55275a7](https://github.com/mohammed-io/letsreview/commit/55275a70ddea21f0597f4eaa5edc85b6373ed99b))
- harness errors carry the stdout tail when stderr is silent (opencode quota/no-route JSON) ([8cab1e4](https://github.com/mohammed-io/letsreview/commit/8cab1e41a572fa964375a29fc3e7d5ba1f441ee5))
- go-migration support + v2 ensure for drifted comments.sent_at; migration-agnostic doctor schema assertion ([5d33c2b](https://github.com/mohammed-io/letsreview/commit/5d33c2bcb0516546417612e3d92211071d0a289c))
- retry flips the pipeline banner instantly via optimistic snapshot patch; surface server retry errors ([b4d86ac](https://github.com/mohammed-io/letsreview/commit/b4d86ac2b81f1bd078bb2e669ac993a6fa74170d))
- harness version timeout degrades to note, not failure ([cafb905](https://github.com/mohammed-io/letsreview/commit/cafb9055fd680bf97147e6ee5d9c6b96a51152ce))
- pipeline callbacks survive close; atomic retry admission; sse snapshot ordering ([f017519](https://github.com/mohammed-io/letsreview/commit/f017519aaf8dc6a1aea27ca3ee6f8321cae96c07))
- resolve sandbox roots through symlinks and fix hydration totals ([a0709dd](https://github.com/mohammed-io/letsreview/commit/a0709ddd59a36085b79c8136c9fde1bd2d3bcdd9))
- make the enforced sandbox and strict validation actually run ([a5187e7](https://github.com/mohammed-io/letsreview/commit/a5187e7e3e41ba40c63c3891ccd0b660dfbba21f))
- named React hook imports in DiffColumn ([ed5dc9d](https://github.com/mohammed-io/letsreview/commit/ed5dc9d7963a9f32fc24a033455bad57fbe3f9d6))
- overview stats and security rail wiring ([c749450](https://github.com/mohammed-io/letsreview/commit/c7494506feb511b254125706ad633a8e1aa49df0))
- restore viewed-file guard in row model ([bc666e3](https://github.com/mohammed-io/letsreview/commit/bc666e3a0361f9fb2694e141b2b3e87fd7fa939f))
- clamp file panel width, let diff area claim flex space ([f6e3fd6](https://github.com/mohammed-io/letsreview/commit/f6e3fd6a465674d27560751a307bd4ca8921ca97))
- mock fixture context lines use live API ctx kind ([ee41480](https://github.com/mohammed-io/letsreview/commit/ee4148088fbb04826d1712f88829d0a79da3b7f2))

### Changed
- run harnesses through ACP adapters and remove append MCP ([722677b](https://github.com/mohammed-io/letsreview/commit/722677b41f4745ec7a69bcaf061e3ecb367a0efb))
- single-invocation per-pass pipeline, cancel deletes session, doc sync ([b0937dd](https://github.com/mohammed-io/letsreview/commit/b0937dd3ff8063224aca88d9a0504d7627ca4aa2))
- drop transient UI verification screenshots ([354f1ab](https://github.com/mohammed-io/letsreview/commit/354f1abb333836e081ad47a193e775b1fd1a5c7b))
- single-source review policy, dedupe pass templates (QALAMIO-69) ([2703e38](https://github.com/mohammed-io/letsreview/commit/2703e38c69810c91ee6879146245db163a7cefdf))
- five pass structs behind a Pass interface (QALAMIO-67) ([cf4b708](https://github.com/mohammed-io/letsreview/commit/cf4b708d16a684d92af092121d9a5f5867890a4b))
- pipeline logic into service package (QALAMIO-67) ([200e503](https://github.com/mohammed-io/letsreview/commit/200e5039c8e41997e7f2fa12646011a8b6ac5214))
- completed records — runner manager, canvas fit, line cap ([9757834](https://github.com/mohammed-io/letsreview/commit/9757834e36c3b782736c582a7249946e56608087))
- pass titles are data on the pass object ([33e0e85](https://github.com/mohammed-io/letsreview/commit/33e0e85293da11d592a5f96fc65435029e845ea8))
- extract pipeline run manager (QALAMIO-66) ([655e631](https://github.com/mohammed-io/letsreview/commit/655e6311a3ee20de2233e72646e8b1c6fe7d0103))
- storage story is SQLite — fix stale legacy-path claims ([6e3047b](https://github.com/mohammed-io/letsreview/commit/6e3047b8a43b55ff780737faf6c7c7d73c873c54))
- security and review run one invocation over the whole diff ([19b1937](https://github.com/mohammed-io/letsreview/commit/19b1937189db7d2daae619b735f6ccb218664cb5))
- every pipeline Exec map covers the diagrams pass ([9d0c5c7](https://github.com/mohammed-io/letsreview/commit/9d0c5c77671c6ced2fb4e3dd5fd3a355a62a75b1))
- pass-log frames are part of the stream grammar ([01f9d0b](https://github.com/mohammed-io/letsreview/commit/01f9d0b531350f23a421ef8e384b7810ba0d0338))
- drop timeout comment ([354e6f1](https://github.com/mohammed-io/letsreview/commit/354e6f11e184e1c7ecef8f94ac4534682beed169))
- checkpoint in-flight work before platform build-out ([e6326ac](https://github.com/mohammed-io/letsreview/commit/e6326ac1926a0bd0bc5f8903f1251fc130025024))
- adapt pass-runner tests to the policy-aware signatures ([ac85f17](https://github.com/mohammed-io/letsreview/commit/ac85f17e54bf0cbed65d26efe88275f1c5828064))
- runId in pipeline status API and worktree-aware state path ([fbe1452](https://github.com/mohammed-io/letsreview/commit/fbe14522cbf36a7319f106e258f6b2c775e1ad33))
- React SPA direction (vite HMR dev, embedded dist), chrome-devtools-only verification ([ce8ab89](https://github.com/mohammed-io/letsreview/commit/ce8ab89d690ead36545e39af12645c7a47718c10))
- spec v3 — CodeRabbit layers (ordered domain groups, computed counts, two-stage prompt) ([6aa302b](https://github.com/mohammed-io/letsreview/commit/6aa302b59d99d4f1ab8d7f3fbb11862b482abd40))
- spec v2 — feature-domain grouping at patch (hunk) granularity ([3846d58](https://github.com/mohammed-io/letsreview/commit/3846d5843ed1dd54a6467c47d8a50d4ffacea005))
- implementation plan for CodeRabbit revamp (6 phases, UI-first) ([44cacad](https://github.com/mohammed-io/letsreview/commit/44cacadf8fe9723594a6bb9761147a3b180b1f87))
- spec for CodeRabbit-style revamp (UI-first, embedded agent, canvas) ([e71a856](https://github.com/mohammed-io/letsreview/commit/e71a856d4cdaa18b1e780cb1bfa898c87a16083d))


## [v0.0.5] - 2026-05-17

[Full Changelog](https://github.com/mohammed-io/letsreview/compare/v0.0.3...v0.0.5)

### Changed
- add the correct version file to git ([44655a7](https://github.com/mohammed-io/letsreview/commit/44655a725ea7e8b5bf0613b8bd9780e72e8a3106))
- move main package to root for shorter go install path ([bf5a53f](https://github.com/mohammed-io/letsreview/commit/bf5a53f976f6368af426295c2807371b88c84844))


## [v0.0.4] - 2026-05-17

[Full Changelog](https://github.com/mohammed-io/letsreview/compare/v0.0.3...v0.0.4)

### Changed
- move main package to root for shorter go install path ([bf5a53f](https://github.com/mohammed-io/letsreview/commit/bf5a53f976f6368af426295c2807371b88c84844))


## [v0.0.3] - 2026-05-17

[Full Changelog](https://github.com/mohammed-io/letsreview/compare/v0.0.2...v0.0.3)

### Added
- shift+arrow keys extend selection like shift+j/k ([414aaf3](https://github.com/mohammed-io/letsreview/commit/414aaf357744d99135e31861605898e17d97b48f))

### Changed
- add agent work file ([48d136b](https://github.com/mohammed-io/letsreview/commit/48d136b2c8b7255fe2a8c5dbdae33dbb08b9b6b8))
- Add philosophy section ([7b7e1d8](https://github.com/mohammed-io/letsreview/commit/7b7e1d8f115de0080e6bda3c60eff88183c44b06))
- remove cmd/mcp legacy entrypoint ([d29a1fe](https://github.com/mohammed-io/letsreview/commit/d29a1fe2a070a34b2a78085a797e429fc8de86ca))
- remove sessions mode, live-only UI with polling ([45ba553](https://github.com/mohammed-io/letsreview/commit/45ba5532a7ff6092660bcb66b4051a16e4c70913))

<details>
<summary>Other</summary>

- Clean up ([73b215e](https://github.com/mohammed-io/letsreview/commit/73b215e6014cdec153fff6382ca594ec19494cb3))

</details>


## [v0.0.2] - 2026-05-16

[Full Changelog](https://github.com/mohammed-io/letsreview/compare/v0.0.1...v0.0.2)

### Added
- add comment resolve status for AI agent feedback ([3cfdee7](https://github.com/mohammed-io/letsreview/commit/3cfdee71397b99e98653aa00eebe773a703935c2))

### Fixed
- it's ok to leave the field empty ([c1ebb6b](https://github.com/mohammed-io/letsreview/commit/c1ebb6bfb775a14d93f86c36887d0bb06219eb48))

### Changed
- migrate to cobra, require repo arg ([29c46a0](https://github.com/mohammed-io/letsreview/commit/29c46a00362aa45eb9bbd7c86f4638231bc30992))

<details>
<summary>Other</summary>

- Add option for no-open ([7e22fc5](https://github.com/mohammed-io/letsreview/commit/7e22fc5373dfee50e61ea0d47524cb2888dff48f))

</details>


## [v0.0.1] - 2026-05-16

[Full Changelog](https://github.com/mohammed-io/letsreview/compare/...v0.0.1)

### Added
- async event model, unlimited reviews, shift+j/k extend, multi-pid ([ed338bd](https://github.com/mohammed-io/letsreview/commit/ed338bd86f04fff1db6d8c23785bbf9226c78915))
- add review cockpit, keyboard nav, auto-open browser, PID management ([a6fe085](https://github.com/mohammed-io/letsreview/commit/a6fe085e1bc11555a578e51ba7e2a4f6125bd92b))
- add review server flow ([356ab6d](https://github.com/mohammed-io/letsreview/commit/356ab6d047dbfffc64c78e4290e79c67ce684bb3))
- add inline review, multi-project support, and session persistence ([b6d614e](https://github.com/mohammed-io/letsreview/commit/b6d614ecd9fd8eb43275f1e37fb9a3fe7a9903cf))

### Fixed
- default wait timeout 15min, sync explanation in inline panel ([aeeade1](https://github.com/mohammed-io/letsreview/commit/aeeade18737c9caede596db9f820d6be5600af5d))
- clamp line nav to code lines ([7db482c](https://github.com/mohammed-io/letsreview/commit/7db482c6f83d8a26a0a62ed4439c11c415628b63))

### Changed
- fix module name ([6d50ef6](https://github.com/mohammed-io/letsreview/commit/6d50ef6185903ce0ff99eec92fb7a3a9ee4a1370))
- update README/HANDBOOK for async event model, add screenshot, Makefile, MCP client setup ([06551ee](https://github.com/mohammed-io/letsreview/commit/06551ee8fddfc62522491b7763cd6d57864d3403))
- the agent work files ([4130e0f](https://github.com/mohammed-io/letsreview/commit/4130e0f01c362c320492ce5d9d75fa7b755d9a79))

<details>
<summary>Other</summary>

- Improve README ([90fe949](https://github.com/mohammed-io/letsreview/commit/90fe949cc73422012a1a1be3ef793e3c1bc28492))
- Ignore kilo files ([02544c7](https://github.com/mohammed-io/letsreview/commit/02544c7f7812f96f4f64e34d882de52f0bdc9f9a))
- Add live diff mode with auto-refresh ([b80bcb3](https://github.com/mohammed-io/letsreview/commit/b80bcb3294615a5b3cbb98340a100997e4b52a52))
- letsreview diff viewer ([a631720](https://github.com/mohammed-io/letsreview/commit/a631720195c3cf1a216e829dfecfc723249bdd34))

</details>


# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

