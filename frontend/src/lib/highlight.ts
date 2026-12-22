/** Colours code. It knows words and strings, not grammar, which is enough to read by. */

export type Kind = "comment" | "string" | "number" | "keyword" | "name";
export interface Part {
  text: string;
  kind?: Kind;
}

type Rule = [Kind, RegExp];

// Code comes from other people, so no pattern may get slow on odd text: each either
// starts at the edge of a word or line, or takes whatever it started on.
const NUMBER: Rule = ["number", /\b\d[\w.]*/];
const CALL: Rule = ["name", /\b[A-Za-z_]\w*(?=\()/];
const DOUBLE: Rule = ["string", /"(?:\\.|[^"\\\n])*"?/];
const SINGLE: Rule = ["string", /'(?:\\.|[^'\\\n])*'?/];
/** For languages where text can have an apostrophe. */
const QUOTED: Rule = ["string", /'[^'\n]*'/];
const LETTER: Rule = ["string", /'(?:\\.[^'\n]{0,8}|[^'\\\n])'/];
const BACKTICKS: Rule = ["string", /`(?:\\[^]|[^`\\])*`?/];
const SLASHES: Rule = ["comment", /\/\/.*|\/\*[^]*?(?:\*\/|(?![^]))/];
const HASH: Rule = ["comment", /(?:^|[ \t])#.*/];

const words = (list: string): Rule => [
  "keyword",
  new RegExp(`\\b(?:${list.replaceAll(" ", "|")})\\b`),
];

interface Language {
  names: string;
  rules: Rule[];
  /** Recognizes code whose language nobody named. Sentences have to stay plain. */
  looks?: RegExp;
  anyCase?: boolean;
}

/** In the order in which they are tried on code without a name. */
const languages: Language[] = [
  {
    names: "json json5 jsonc",
    looks: /^\s*[{[]\s*(?:"[^"\n]*"\s*:|[{[]\s*")/,
    rules: [
      SLASHES,
      ["name", /"(?:\\.|[^"\\\n])*"(?=[ \t]*:)/],
      DOUBLE,
      NUMBER,
      words("true false null"),
    ],
  },
  {
    names: "html xml svg vue svelte",
    looks: /<\/[a-z][\w-]*>|<!doctype/i,
    rules: [
      ["comment", /<!--[^]*?(?:-->|(?![^]))/],
      ["keyword", /<\/?[\w:-]+|\/?>/],
      ["name", /[ \t\n][\w:@.-]+(?==)/],
      DOUBLE,
      QUOTED,
    ],
  },
  {
    names: "go golang",
    looks: /^package main$|\bfunc (?:\([^()\n]*\) )?\w+\(|\w := /m,
    rules: [
      SLASHES,
      DOUBLE,
      LETTER,
      BACKTICKS,
      words(
        "break case chan const continue default defer else fallthrough false for func go goto if import interface map nil package range return select struct switch true type var",
      ),
      NUMBER,
      CALL,
    ],
  },
  {
    names: "rust rs",
    looks: /\bfn \w+[(<]|\blet mut \w|\bprintln!/,
    rules: [
      SLASHES,
      DOUBLE,
      LETTER,
      words(
        "as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait true type unsafe use where while",
      ),
      NUMBER,
      CALL,
    ],
  },
  {
    names: "python py",
    looks:
      /^[ \t]*(?:def \w+\(|class \w+(?:\([^()\n]*\))?:[ \t]*$|for \w+(?:, ?\w+)* in .+:[ \t]*\n[ \t]+\S|print\(|(?:from [\w.]+ )?import [\w.]+(?: as \w+)?(?:, ?[\w.]+(?: as \w+)?)*[ \t]*$)/m,
    rules: [
      HASH,
      ["string", /"""[^]*?(?:"""|(?![^]))/],
      DOUBLE,
      SINGLE,
      ["name", /@\w+/],
      words(
        "and as assert async await break case class continue def del elif else except False finally for from global if import in is lambda match None nonlocal not or pass raise return self True try while with yield",
      ),
      NUMBER,
      CALL,
    ],
  },
  {
    names: "sql sqlite postgres mysql",
    looks:
      /^\s*(?:SELECT [^]*\bFROM |INSERT INTO |CREATE TABLE |DELETE FROM |UPDATE \w+ SET |(?:select|insert into|create table|delete from|update) [^]*;\s*$)/,
    anyCase: true,
    rules: [
      ["comment", /--.*|\/\*[^]*?(?:\*\/|(?![^]))/],
      QUOTED,
      DOUBLE,
      words(
        "add all alter and as asc begin between blob by case commit create default delete desc distinct drop else end exists foreign from group having if in index inner insert int integer into is join key left like limit not null offset on or order outer primary real references right select set table text then union unique update values varchar when where with",
      ),
      NUMBER,
      CALL,
    ],
  },
  {
    names: "c h cpp c++ hpp cs c# csharp java kotlin kt swift php dart scala",
    looks:
      /^[ \t]*#include\b|\bint main\(|^[ \t]*public (?:static|class|void|final) .*[({]|\bstd::/m,
    rules: [
      SLASHES,
      ["keyword", /^[ \t]*#[ \t]*\w+/],
      DOUBLE,
      SINGLE,
      words(
        "abstract auto bool boolean break byte case catch char class const constexpr continue data default delete do double else enum extends extern false final finally float for foreach fun func function guard if implements import in init int interface internal let long namespace new nil null nullptr object override package private protected public return self short signed sizeof static string struct super switch template this throw throws true try typedef typename union unsigned using val var virtual void volatile when where while",
      ),
      NUMBER,
      CALL,
    ],
  },
  {
    names: "bash sh shell zsh console fish",
    looks:
      /^#!.*sh\b|^\$ [a-z.\/~]|^[ \t]*(?:sudo \w|(?:apt|brew|npm|pip) (?:install|run) |git (?:add|clone|commit|push|pull|checkout|status|log)\b|docker (?:run|compose|exec|pull)\b|curl .*https?:|cd \S+$|export \w+=|echo ["'$])/m,
    rules: [
      HASH,
      DOUBLE,
      QUOTED,
      ["name", /\$(?:\w+|\{[^}\n]*\}?)/],
      words(
        "case cd do done echo elif else esac exit export fi for function if in local return set source sudo then unset until while",
      ),
      NUMBER,
    ],
  },
  {
    names: "js javascript jsx mjs ts typescript tsx",
    looks:
      /\b(?:const|let|var) (?:[\w$]+(?:: ?[\w$<>[\]|. ]+)? ?=|[{[])|\) ?=> ?|=> ?[{(]|\bfunction ?\*? ?[\w$]*\([^()\n]*\)\s*\{|\b(?:if|for|while) ?\([^()\n]*\)\s*\{|^import [^'"\n]* from ["']|\bconsole\.\w+\(/m,
    rules: [
      SLASHES,
      DOUBLE,
      SINGLE,
      BACKTICKS,
      words(
        "as async await break case catch class const continue default delete do else enum export extends false finally for from function if implements import in instanceof interface let new null of private protected public readonly return static super switch this throw true try type typeof undefined var void while yield",
      ),
      NUMBER,
      CALL,
    ],
  },
  {
    names: "css scss less",
    looks: /[\w)\]-] \{\s*(?:--)?[a-z][\w-]*: ?[^;\n]+;/,
    rules: [
      SLASHES,
      DOUBLE,
      SINGLE,
      ["keyword", /@[\w-]+/],
      ["name", /(?:^|[;{ \t])[\w-]+(?=[ \t]*:)/],
      ["number", /#[\da-fA-F]{3,8}\b|\b\d[\w.%]*/],
    ],
  },
  {
    names: "ruby rb",
    rules: [
      HASH,
      DOUBLE,
      SINGLE,
      words(
        "alias and begin break case class def do else elsif end ensure false for if in module next nil not or redo require rescue retry return self super then true unless until when while yield",
      ),
      NUMBER,
      CALL,
    ],
  },
  {
    names: "lua",
    rules: [
      ["comment", /--.*/],
      DOUBLE,
      SINGLE,
      words(
        "and break do else elseif end false for function goto if in local nil not or repeat return then true until while",
      ),
      NUMBER,
      CALL,
    ],
  },
  {
    names: "yaml yml toml ini env conf",
    rules: [
      HASH,
      ["keyword", /^\[.*\][ \t]*$/],
      ["name", /^[ \t]*(?:- )?[\w.-]+(?=[ \t]*[:=])/],
      DOUBLE,
      QUOTED,
      words("true false null yes no"),
      NUMBER,
    ],
  },
];

const patterns = new Map<Language, RegExp>();

function patternOf(language: Language) {
  let pattern = patterns.get(language);
  if (!pattern) {
    const source = language.rules.map(([, { source }]) => `(${source})`).join("|");
    patterns.set(language, (pattern = new RegExp(source, language.anyCase ? "gim" : "gm")));
  }
  return pattern;
}

/** Splits code into its parts. Without a language it makes a guess, and leaves what it doesn't know plain. */
export function highlight(code: string, name: string): Part[] {
  const wanted = name.toLowerCase();
  const language = languages.find((l) =>
    wanted ? l.names.split(" ").includes(wanted) : l.looks?.test(code),
  );
  if (!language) return [{ text: code }];
  const parts: Part[] = [];
  let last = 0;
  for (const match of code.matchAll(patternOf(language))) {
    if (match.index > last) parts.push({ text: code.slice(last, match.index) });
    const rule = match.findIndex((group, i) => i && group !== undefined) - 1;
    parts.push({ text: match[0], kind: language.rules[rule][0] });
    last = match.index + match[0].length;
  }
  if (last < code.length) parts.push({ text: code.slice(last) });
  return parts;
}
