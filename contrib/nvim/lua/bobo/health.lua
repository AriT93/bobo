local M = {}
function M.check()
  vim.health.start("bobo.nvim")
  local exe = require("bobo").config.executable
  if vim.fn.executable(exe) == 1 then
    vim.health.ok(exe .. " is on PATH")
    local result = vim.system({exe,"-version"},{text=true}):wait()
    if result.code == 0 then vim.health.info(vim.trim(result.stdout or "")) else vim.health.warn("bobo -version failed") end
  else vim.health.error("bobo executable not found: " .. exe) end
  vim.health.info("Chrome/Chromium and daemon availability are checked by bobo when used")
end
return M
