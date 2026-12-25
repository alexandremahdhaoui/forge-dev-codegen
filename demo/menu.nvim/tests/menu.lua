local plugin = vim.fn.fnamemodify(arg[0], ':p:h:h')
local project = vim.fn.tempname()

local function write(file, text)
  vim.fn.mkdir(vim.fs.dirname(project .. '/' .. file), 'p')
  vim.fn.writefile(vim.split(text, '\n'), project .. '/' .. file)
end

local function open(file)
  vim.cmd.edit(vim.fn.fnameescape(project .. '/' .. file))
end

local function expect(what, wanted, read)
  local found
  vim.wait(20000, function()
    found = read()
    return vim.deep_equal(found, wanted)
  end, 20)
  assert(vim.deep_equal(found, wanted), ('%s\nwanted %s\ngot %s'):format(what, vim.inspect(wanted), vim.inspect(found)))
  print('ok      ' .. what)
end

local function messages()
  return vim.tbl_map(function(found) return found.message end, vim.diagnostic.get(0))
end

write('guests.txt', 'Ada')
write('menu.yaml', 'dishes:\n  caviar: {}')
write('weeks/one.yaml', 'monday: caviar\ncook: Bob')
write('menu.yaml.copy', 'dishes: {}')
write('script.copy', '#!/bin/sh')
write('other.yaml', 'a: [')
write('notes', 'a text')

vim.env.MENU_MENU_DIR = project
vim.opt.swapfile = false
vim.cmd.filetype('on')
vim.cmd.source(plugin .. '/plugin/zz_generated_menu.lua')

open('menu.yaml')
expect('a file of the tool gets the findings of the server', { 'caviar has no price' }, messages)

open('weeks/one.yaml')
expect('a second file uses the same server', { 'the guest "Bob" is unknown, the guests are Ada' }, messages)

open('menu.yaml.copy')
expect('a copy without a type gets the type from lsp.yaml', 'menu-copy', function() return vim.bo.filetype end)
expect('the server recognizes the copy', { 'this file is a copy, change menu.yaml' }, messages)

open('script.copy')
expect('a type that Neovim finds in the content stays', 'sh', function() return vim.bo.filetype end)
expect('the server recognizes the copy with another type', { 'this file is a copy, change menu.yaml' }, messages)

for _, foreign in ipairs({ 'other.yaml', 'notes' }) do
  open(foreign)
  vim.wait(1000)
  expect('no server starts for the foreign file ' .. foreign, 0, function() return #vim.lsp.get_clients({ bufnr = 0 }) end)
end

expect('one server handles all files', 1, function() return #vim.lsp.get_clients() end)

vim.fn.delete(project, 'rf')
