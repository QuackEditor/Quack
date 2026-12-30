// The pre-7 TypeScript language server only publishes diagnostics for open
// documents. Use the project's compiler API for the rest, with the same drafts.
const path = require("node:path")
const fs = require("node:fs")
const projectCompiler = path.resolve("node_modules/typescript/lib/typescript.js")
const ts = process.argv[2] === "typescript-language-server" && fs.existsSync(projectCompiler)
  ? require(projectCompiler)
  : require(require.resolve("typescript", { paths: [process.argv[1]] }))
const { configs, drafts } = JSON.parse(fs.readFileSync(0, "utf8"))
const seen = new Set()
const reports = Object.create(null)

function local(file) {
  const name = path.relative(process.cwd(), file)
  return !path.isAbsolute(name) && !name.split(path.sep).some(part => part === ".." || part === "node_modules")
}

for (const config of configs) {
  if (!local(config) || seen.has(config)) continue
  seen.add(config)
  const parsed = ts.getParsedCommandLineOfConfigFile(config, {}, {
    ...ts.sys, onUnRecoverableConfigFileDiagnostic() {},
  })
  if (!parsed) continue
  for (const ref of parsed.projectReferences || []) configs.push(ts.resolveProjectReferencePath(ref))
  if (!parsed.fileNames.length) continue

  const host = ts.createCompilerHost(parsed.options)
  const read = host.readFile
  host.readFile = file => drafts[path.resolve(file)] ?? read(file)
  const program = ts.createProgram({
    rootNames: parsed.fileNames, options: parsed.options, projectReferences: parsed.projectReferences, host,
  })
  for (const source of program.getSourceFiles()) {
    const file = path.resolve(source.fileName)
    if (!local(file) || drafts[file] !== undefined || reports[file]) continue
    const problems = [...program.getSyntacticDiagnostics(source), ...program.getSemanticDiagnostics(source)]
    const position = offset => source.getLineAndCharacterOfPosition(offset)
    for (const d of problems) {
      if (d.start == null || d.category > ts.DiagnosticCategory.Error) continue
      const items = reports[file] ??= []
      items.push({
        range: { start: position(d.start), end: position(d.start + d.length) },
        severity: d.category === ts.DiagnosticCategory.Error ? 1 : 2,
        message: ts.flattenDiagnosticMessageText(d.messageText, "\n"), code: d.code, source: "ts",
      })
    }
  }
}
process.stdout.write(JSON.stringify(reports))
