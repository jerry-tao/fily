import assert from "node:assert/strict";
import test from "node:test";
import english from "../src/i18n/en.json";
import service from "../src/i18n/service-en.json";
import { preferredLocale, translator } from "../src/i18n/translate";
import { formatTime } from "../src/lib/format";

const en = translator("en");
const zh = translator("zh-CN");

test("explicit choice wins, then the first supported browser language, then Chinese", () => {
  assert.equal(preferredLocale("en", ["zh-Hans"]), "en");
  assert.equal(preferredLocale("zh-CN", ["en-US"]), "zh-CN");
  assert.equal(preferredLocale("invalid", ["fr", "en-GB", "zh"]), "en");
  assert.equal(preferredLocale(null, ["zh-TW", "en"]), "zh-CN");
  assert.equal(preferredLocale(null, ["fr"]), "zh-CN");
});

test("translations preserve every slot, including reordered names and paths", () => {
  const slots = (text: string) => [...text.matchAll(/\{(\d+)\}/g)].map(m => m[1]).sort();
  for (const [key, text] of Object.entries(english)) {
    assert.ok(text.trim(), key);
    assert.deepEqual(slots(key), slots(text), key);
  }
  for (const [source, text] of Object.entries(service)) {
    const fields = source.match(/%(?:[dsw]|\.2f)/g) ?? [];
    assert.deepEqual(slots(text), fields.map((_, index) => String(index)), source);
  }
  assert.equal(en("打开{0}的原图 #{1}", "用户 {1} $&", 7), "Open original photo #7 of 用户 {1} $&");
  assert.equal(zh("打开{0}的原图 #{1}", "Name", 7), "打开Name的原图 #7");
});

test("counts agree and date formatting uses the selected locale", () => {
  assert.equal(en("{0} 首歌曲 · {1} 个来源", 1, 2), "1 song · 2 sources");
  assert.equal(en("{0} 首歌曲 · {1} 个来源", 0, 1), "0 songs · 1 source");
  assert.equal(en("{0} 张专辑", 1), "1 album");
  assert.equal(en("{0} 张专辑", 3), "3 albums");
  assert.equal(zh("{0} 项", 1), "1 项");
  const date = "2025-04-18T04:00:00Z";
  assert.notEqual(formatTime(date, en.locale), formatTime(date, zh.locale));
});

test("existing notifications, nested errors and warnings render without mutating user data", () => {
  assert.equal(en.message("账户名或密码错误"), "Incorrect username or password");
  assert.equal(zh.message("invalid bucket name"), "存储桶名称无效");
  assert.equal(zh.message("file size or checksum does not match metadata"), "文件大小或校验和与元数据不符");
  assert.equal(en.message("读取来源失败：无法读取系统信息"), "Couldn’t read source: " + en("无法读取系统信息"));
  assert.equal(en.message("已更新「%s」的文件索引。"), "Updated the file index for “%s”.");
  assert.equal(en.message("「照片」已同步到 1 个备份目标。"), "Synced “照片” to 1 backup destination.");
  assert.equal(en.message("「音乐」：无法读取 NFO：文件过大"), "“音乐”: Couldn’t read NFO: File too large");
  assert.equal(en.message("共 2 个来源，检查了 3 个文件。文件失败 1 个，来源读取失败 0 个。"),
    "Checked 3 files across 2 sources. 1 file failed. Couldn’t read 0 sources.");
  assert.equal(en.warning("音乐/中文.cue：CUE 第 8 行重复指定 INDEX 01"), "音乐/中文.cue: Duplicate INDEX 01 on CUE line 8");
  assert.equal(
    en.warning("Music/Album[EN].cue：多份 CUE 引用同一音频「Album.wav」，已优先使用「Album[CN].cue」，忽略此文件"),
    "Music/Album[EN].cue: Multiple CUE sheets reference “Album.wav”. Using “Album[CN].cue” and ignoring this file.",
  );
  assert.equal(en.message("未知的第三方错误"), "未知的第三方错误");
  assert.equal(en.message("constructor"), "constructor");
});
