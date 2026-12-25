import test from "node:test"
import assert from "node:assert/strict"
import {mkdtemp,readFile,readdir,rm} from "node:fs/promises"
import {tmpdir} from "node:os"
import {join} from "node:path"
import {saveExport} from "./providers.mjs"
test("export publishes complete output without replacing a prior file",async t=>{
 const dir=await mkdtemp(join(tmpdir(),"export-check-"))
 t.after(()=>rm(dir,{recursive:true,force:true}))
 const file=join(dir,"test.md")
 await saveExport(file,Buffer.from("第一版"))
 await assert.rejects(saveExport(file,Buffer.from("next")),{code:"EEXIST"})
 assert.equal(await readFile(file,"utf8"),"第一版")
 assert.deepEqual(await readdir(dir),["test.md"])
})
