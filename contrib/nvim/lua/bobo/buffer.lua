local M = {}
local ns = vim.api.nvim_create_namespace("bobo-links")

local function state(buf) return vim.b[buf].bobo end
local function target(buf)
  local s = state(buf)
  if not s then return nil end
  local line = vim.api.nvim_get_current_line()
  local col = vim.api.nvim_win_get_cursor(0)[2]
  local spans = {}
  for a, marker, n, z in line:gmatch("()(%[(%d+)%])()") do
    local number = tonumber(line:sub(a + 1, z - 2))
    if s.links[number] then spans[#spans + 1] = { a, z, number } end
  end
  if #spans == 0 then
    local word = vim.fn.expand("<cWORD>")
    if word:match("^https?://") then return word end
    return nil
  end
  local chosen, dist
  for _, span in ipairs(spans) do
    local d = col < span[1] - 1 and span[1] - 1 - col or (col > span[2] - 1 and col - span[2] + 1 or 0)
    if not dist or d < dist then chosen, dist = span, d end
  end
  return s.links[chosen[3]]
end

function M.current_url(buf)
  return target(buf or vim.api.nvim_get_current_buf())
end

local function open(url) if url then require("bobo").open(url) else vim.notify("bobo: no link or URL", vim.log.levels.ERROR) end end

function M.render(buf, page, requested)
  local old = state(buf)
  local links = {}
  for _, link in ipairs(page.links or {}) do links[tonumber(link.n)] = link.url end
  local final = page.final_url or requested
  vim.bo[buf].modifiable = true
  local lines = {}
  if page.byline and page.byline ~= "" then lines = { page.byline, "" } end
  vim.list_extend(lines, vim.split(page.text or "", "\n", { plain = true }))
  vim.api.nvim_buf_set_lines(buf, 0, -1, false, lines)
  vim.b[buf].bobo = { url = requested, final_url = final, title = page.title, links = links,
    back = old and old.back or {}, forward = old and old.forward or {} }
  vim.api.nvim_buf_clear_namespace(buf, ns, 0, -1)
  for i, line in ipairs(lines) do
    for a, marker, n, z in line:gmatch("()(%[(%d+)%])()") do
      local n = tonumber(line:sub(a + 1, z - 2))
      if links[n] then vim.api.nvim_buf_set_extmark(buf, ns, i - 1, a - 1, { end_col = z - 1, hl_group = "BoboLink" }) end
    end
  end
  vim.bo[buf].filetype = "bobo"
  vim.bo[buf].buftype = "nofile"
  vim.bo[buf].bufhidden = "hide"
  vim.bo[buf].swapfile = false
  vim.bo[buf].modifiable = false
  vim.wo.wrap, vim.wo.linebreak = true, true
  vim.wo.winbar = (page.title and page.title ~= "" and page.title .. "  " or "") .. final
  M.map(buf)
end

-- A page chooses its links; one may name a local file or start an app.
function M.open_external(url)
  if not url then return end
  if url:match("^https?:") or url:match("^mailto:") or vim.fn.confirm("Open " .. url .. " outside Neovim?", "&Yes\n&No", 2) == 1 then
    vim.ui.open(url)
  end
end

function M.map(buf)
  local function map(lhs, rhs) vim.keymap.set("n", lhs, rhs, { buffer = buf, silent = true }) end
  map("<CR>", function() open(target(buf)) end); map("gx", function() open(target(buf)) end)
  map("<Tab>", function() vim.fn.search([[\[\d\+\]], "W") end)
  map("<S-Tab>", function() vim.fn.search([[\[\d\+\]], "bW") end)
  map("f", function() vim.ui.input({ prompt = "Link number: " }, function(n) local s=state(buf); local u=s and s.links[tonumber(n)]; if u then open(u) else vim.notify("bobo: unknown link number") end end) end)
  map("H", function() require("bobo").back() end); map("L", function() require("bobo").forward() end)
  map("R", function() require("bobo").reload() end)
  map("o", function() require("bobo").prompt() end)
  map("&", function() M.open_external(target(buf) or (state(buf) and state(buf).final_url)) end)
  map("t", function() require("bobo").later(target(buf) or (state(buf) and state(buf).final_url)) end)
  map("q", function() vim.cmd("close") end)
  for lhs, rhs in pairs({ ["<Plug>(bobo-follow)"]=function() open(target(buf)) end, ["<Plug>(bobo-next)"]=function() vim.fn.search([[\[\d\+\]],"W") end, ["<Plug>(bobo-prev)"]=function() vim.fn.search([[\[\d\+\]],"bW") end }) do map(lhs,rhs) end
end

function M.create(url)
  local name = "bobo://" .. url
  local buf = vim.fn.bufnr(name)
  if buf < 0 then buf = vim.api.nvim_create_buf(true, true); vim.api.nvim_buf_set_name(buf, name) end
  vim.api.nvim_set_current_buf(buf)
  return buf
end

return M
