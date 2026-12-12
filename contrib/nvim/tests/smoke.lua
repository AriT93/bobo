local root = vim.fn.getcwd()
vim.opt.rtp:prepend(root .. "/contrib/nvim")
vim.cmd("runtime plugin/bobo.lua")
local fake = vim.fn.tempname()
vim.fn.writefile({
  "#!/bin/sh",
  "if [ \"$1\" = \"-dump\" ]; then",
  "  printf '%s\\n' '{\"url\":\"https://example.test\",\"final_url\":\"https://example.test/final\",\"title\":\"Example\",\"byline\":\"Author\",\"text\":\"Body [1]\",\"links\":[{\"n\":1,\"url\":\"https://example.test/next\"}]}'",
  "fi",
}, fake)
vim.fn.setfperm(fake, "rwx------")
require("bobo").setup({ executable = fake })
vim.cmd("Bobo https://example.test")
vim.wait(3000, function() return vim.bo.filetype == "bobo" end, 10)
assert(vim.bo.filetype == "bobo", "page did not render")
assert(table.concat(vim.api.nvim_buf_get_lines(0,0,-1,false),"\n") == "Author\n\nBody [1]", "rendered content mismatch")
assert(vim.b.bobo.final_url == "https://example.test/final", "final URL missing")
assert(vim.b.bobo.links[1] == "https://example.test/next", "link not indexed")
vim.cmd("BoboCancel")
vim.fn.delete(fake)
print("bobo.nvim smoke test passed")
vim.cmd("qa!")
