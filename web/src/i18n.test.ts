import assert from "node:assert/strict";
import { test } from "node:test";
import { en, interpolate, messagesFor, ptBR, translator } from "./i18n.ts";

test("{name} is replaced, and unknown names stay", () => {
  assert.equal(interpolate("{a} and {b}, {a}", { a: 1, b: "x" }), "1 and x, 1");
  assert.equal(interpolate("hi {who}", {}), "hi {who}");
  assert.equal(interpolate("no params {x}"), "no params {x}");
  assert.equal(interpolate("{n} / {max}", { n: 0, max: 4000 }), "0 / 4000");
});

test("the Portuguese bundle has every key and the same placeholders as English", () => {
  const placeholders = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
  assert.deepEqual(Object.keys(ptBR).sort(), Object.keys(en).sort());
  for (const key of Object.keys(en) as (keyof typeof en)[]) {
    assert.deepEqual(placeholders(ptBR[key]), placeholders(en[key]), key);
  }
});

test("a translator uses its bundle, English by default", () => {
  assert.equal(translator()("ref", { ref: "FB-1" }), "Reference FB-1");
  assert.equal(translator(ptBR)("ref", { ref: "FB-1" }), "Referência FB-1");
  assert.equal(messagesFor("pt-BR"), ptBR);
  assert.equal(messagesFor("pt"), ptBR);
  assert.equal(messagesFor("en-US"), en);
  assert.equal(messagesFor("pty"), en);
});
