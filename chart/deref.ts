import $RefParser from "@apidevtools/json-schema-ref-parser";
import fs from "fs";


let schema = JSON.parse(fs.readFileSync('values.schema.json', 'utf8'));
const bundled = await $RefParser.bundle(schema);
fs.writeFileSync('values.schema.json', JSON.stringify(bundled, null, 2) + '\n');

await $RefParser.dereference(bundled);

fs.writeFileSync('values.schema.deref.json', JSON.stringify(bundled, null, 2) + '\n');
