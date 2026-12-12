local M = {}

function M.run(args, cb, opts)
  local cmd = { require("bobo").config.executable }
  vim.list_extend(cmd, require("bobo").config.extra_args)
  vim.list_extend(cmd, args)
  return vim.system(cmd, vim.tbl_extend("force", { text = true }, opts or {}), function(res)
    vim.schedule(function() cb(res.code, res.stdout or "", res.stderr or "") end)
  end)
end

function M.error(code, stderr)
  local detail = vim.trim(stderr or "")
  if code == 3 then return "bobo: page failed to load" .. (detail ~= "" and ": " .. detail or "") end
  if code == 4 then return "bobo: page has no visible content" end
  if code == 5 then return "bobo: bot check; bobo does not work around it" end
  if code == 2 then return "bobo: usage error: " .. detail end
  return "bobo: exited with code " .. code .. (detail ~= "" and ": " .. detail or "")
end

return M
