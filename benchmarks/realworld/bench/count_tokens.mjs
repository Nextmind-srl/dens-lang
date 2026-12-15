// Reads text on stdin, prints the number of cl100k_base tokens (same encoding as tiktoken cl100k_base).
import { encode } from "gpt-tokenizer/encoding/cl100k_base";
let s = "";
process.stdin.setEncoding("utf8");
process.stdin.on("data", (d) => (s += d));
process.stdin.on("end", () => console.log(encode(s).length));
