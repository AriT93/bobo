local M = { config = { executable = "bobo", extra_args = {}, hijack_gx = false, external = false } }
local proc, buffer = require("bobo.proc"), require("bobo.buffer")
local active = {}
local history = { back = {}, forward = {}, current = nil }

function M.setup(opts)
  M.config = vim.tbl_deep_extend("force", M.config, opts or {})
  if M.config.hijack_gx then
    vim.keymap.set("n", "gx", function()
      local url = vim.fn.expand("<cfile>")
      if url:match("^https?://") then M.open(url) else vim.ui.open(url) end
    end, { desc = "Open URL with bobo" })
  end
end

function M.open(input, navigation)
  input = vim.trim(input or "")
  if input == "" then return M.prompt() end
  local prior = M.current()
  if prior then
    history.back = vim.deepcopy(prior.back or history.back)
    history.forward = vim.deepcopy(prior.forward or history.forward)
    history.current = prior.url or history.current
  end
  local buf = buffer.create(input)
  local b = vim.b[buf]
  if history.current and history.current ~= input and not navigation then
    history.back[#history.back + 1] = history.current
    history.forward = {}
  end
  history.current = input
  b.bobo = { url = input, links = {}, back = vim.deepcopy(history.back), forward = vim.deepcopy(history.forward) }
  vim.api.nvim_buf_set_lines(buf, 0, -1, false, { "Loading…" })
  vim.bo[buf].modifiable = false
  b.bobo_request = (b.bobo_request or 0) + 1
  local req = b.bobo_request
  if active[buf] then active[buf]:kill(15) end
  active[buf] = proc.run({ "-dump", "-json", "--", input }, function(code, out, err)
    if not vim.api.nvim_buf_is_valid(buf) or vim.b[buf].bobo_request ~= req then return end
    active[buf] = nil
    if code ~= 0 then vim.bo[buf].modifiable=true; vim.api.nvim_buf_set_lines(buf,0,-1,false,{proc.error(code,err)}); vim.bo[buf].modifiable=false; return end
    local ok, page = pcall(vim.json.decode, out, { luanil = { object = true, array = true } })
    if not ok then
      vim.bo[buf].modifiable = true
      vim.api.nvim_buf_set_lines(buf, 0, -1, false, { "bobo: bad JSON: " .. tostring(page) })
      vim.bo[buf].modifiable = false
      return
    end
    buffer.render(buf, page, input)
    vim.b[buf].bobo.back = vim.deepcopy(history.back)
    vim.b[buf].bobo.forward = vim.deepcopy(history.forward)
  end)
end

function M.prompt() vim.ui.input({prompt="bobo URL or search: "}, function(s) if s and s ~= "" then M.open(s) end end) end
function M.current() return vim.b.bobo end
function M.follow(n) local s=M.current(); if n then if s and s.links[tonumber(n)] then M.open(s.links[tonumber(n)]) end else local u=buffer.current_url(); if u then M.open(u) end end end
function M.back()
  local s = M.current()
  if s and #(s.back or {}) > 0 then
    history.back, history.forward = vim.deepcopy(s.back), vim.deepcopy(s.forward)
    history.current = s.url
    history.forward[#history.forward + 1] = history.current
    local u = table.remove(history.back)
    M.open(u, "back")
  end
end
function M.forward()
  local s = M.current()
  if s and #(s.forward or {}) > 0 then
    history.back, history.forward = vim.deepcopy(s.back), vim.deepcopy(s.forward)
    history.current = s.url
    history.back[#history.back + 1] = history.current
    local u = table.remove(history.forward)
    M.open(u, "forward")
  end
end
function M.reload() local s=M.current(); if s then M.open(s.url) end end
function M.later(url, lines)
  url=url or (M.current() and (M.current().final_url or M.current().url))
  if not url and not lines then return end
  local args = lines and {"-later","-urls-from","-"} or {"-later","--",url}
  proc.run(args, function(code,_,err) vim.notify(code==0 and vim.trim(err) or proc.error(code,err)) end, lines and {stdin=table.concat(lines,"\n")} or nil)
end
function M.serve() vim.system({M.config.executable,"-serve"},{detach=true}); vim.notify("bobo: daemon started") end
function M.capture()
  local s=M.current(); if not s then return end
  proc.run({"-dump","-format","org","--",s.final_url or s.url},function(code,_,err) vim.notify(code==0 and ("bobo: "..vim.trim(err)) or proc.error(code,err)) end)
end
function M.cancel()
  local buf = vim.api.nvim_get_current_buf()
  if active[buf] then
    vim.b[buf].bobo_request = (vim.b[buf].bobo_request or 0) + 1
    active[buf]:kill(15)
    active[buf] = nil
  end
end
function M.term(url)
  local cmd={M.config.executable,"-images","off"}; if url and url~="" then cmd[#cmd+1]="--"; cmd[#cmd+1]=url end
  vim.cmd("botright split"); vim.fn.termopen(cmd)
end
function M.open_external() local u=buffer.current_url(); local s=M.current(); buffer.open_external(u or (s and s.final_url)) end

return M
