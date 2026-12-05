---
title: "Sample Notes"
author: Ann Writer
tags: [a, b]
---

# Introduction

Some *emphasis*, **bold**, ~~struck~~ and `code`. A [relative link](other.md)
and an autolink: https://example.com/page.

## Lists

- one
  - nested a
  - nested b
- two

1. first
2. second

## Tasks

- [x] done task
- [ ] open task

## Table

| Name | Value | Description |
|------|------:|:-----------:|
| alpha | 1 | A long [cell label](table.md) that wraps at 40 columns |
| beta | 22 | **centered** |

## Code

```go
func main() {
	fmt.Println("<hi>")
	fmt.Println("a long line that wraps at the narrow reading width: 世界世界")
}
```

<div class="raw">raw html</div>

Inline <b>tag</b> stays text.

> An ordinary quotation wraps its continuation beneath the quote bar.

> [!NOTE]
> Notes have a blue label.

> [!TIP]
> Tips have a green label.

> [!IMPORTANT]
> Important information has a purple label.

> [!WARNING]
> Warnings have an amber label.

> [!CAUTION]
> Cautions have a red label.

---

![A small diagram](diagram.png)

A footnote[^fixture] and its repeated reference[^fixture].

[^fixture]: A footnote with [a link](footnote.md).
