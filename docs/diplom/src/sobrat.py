#!/usr/bin/env python3
"""Сборка пояснительной записки: Markdown из ../zapiska -> DOCX с рамкой и штампом -> PDF.
Нужны pandoc, python-docx, LibreOffice (soffice), pdftotext."""
import copy, json, pathlib, re, subprocess, sys, tempfile
from docx import Document
from docx.enum.text import WD_ALIGN_PARAGRAPH, WD_LINE_SPACING, WD_TAB_ALIGNMENT, WD_TAB_LEADER, WD_BREAK
from docx.enum.table import WD_ROW_HEIGHT_RULE, WD_CELL_VERTICAL_ALIGNMENT, WD_TABLE_ALIGNMENT
from docx.enum.text import WD_COLOR_INDEX
from docx.oxml import OxmlElement, parse_xml
from docx.oxml.ns import qn
from docx.shared import Mm, Pt, Emu

SRC = pathlib.Path(__file__).parent
DIP = SRC.parent
Z = DIP / "zapiska"
ROOT = DIP.parent.parent
T = json.loads((SRC / "titul.json").read_text(encoding="utf-8"))
PARTS = ["00-vvedenie", "01-teoriya", "02-proektirovanie", "03-konstruirovanie", "04-testirovanie",
         "05-ekonomika", "06-bzhd", "07-zaklyuchenie", "08-istochniki", "09-prilozheniya"]
LISTINGS = ["internal/check/check.go", "internal/policy/policy.go", "internal/gateway/roles.go", "internal/breaker/breaker.go"]
FONT = "Times New Roman"
TEXT_W = Mm(175)
W = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"


def source():
    listings = ""
    for i, f in enumerate(LISTINGS, 1):
        code = (ROOT / f).read_text(encoding="utf-8").replace("\t", "    ")
        listings += f"Листинг Б.{i} – Файл {f}\n\n```go\n{code}\n```\n\n"
    ann = (Z / "00-annotaciya.md").read_text(encoding="utf-8")
    body = "\n\n".join((Z / (p + ".md")).read_text(encoding="utf-8") for p in PARTS).replace("{{LISTINGS}}", listings)
    body = re.sub(r"\$\$(.+?)(?:,)?\s*\\qquad\s*\((\d+\.\d+)\)\$\$", lambda m: "FORMULA $" + m.group(1).strip().rstrip(",") + "$ FNUM(" + m.group(2) + ")", body, flags=re.S)
    figs = len(re.findall(r"^!\[Рисунок", body, re.M))
    tables = len(re.findall(r"^Таблица \d+\.\d+ –", body, re.M))
    return ann, body, figs, tables


def pandoc(md, out):
    subprocess.run(["pandoc", "-f", "markdown+tex_math_dollars-auto_identifiers", "-t", "docx", "--no-highlight",
                    "--resource-path", str(Z), "-o", str(out)], input=md.encode(), check=True)


def fmt(p, align=WD_ALIGN_PARAGRAPH.JUSTIFY, indent=Mm(12.5), spacing=1.5, before=0, after=0, left=None):
    f = p.paragraph_format
    f.alignment = align; f.first_line_indent = indent; f.line_spacing = spacing
    f.space_before = Pt(before); f.space_after = Pt(after)
    if left is not None:
        f.left_indent = left


def font(run, size=14, bold=None, italic=None, name=FONT):
    run.font.name = name; run.font.size = Pt(size)
    rpr = run._r.get_or_add_rPr()
    rf = rpr.find(qn("w:rFonts"))
    if rf is None:
        rf = OxmlElement("w:rFonts"); rpr.insert(0, rf)
    for a in ("w:ascii", "w:hAnsi", "w:cs", "w:eastAsia"):
        rf.set(qn(a), name)
    if bold is not None: run.font.bold = bold
    if italic is not None: run.font.italic = italic


def field(run, code):
    for t, txt in (("begin", None), (None, code), ("separate", None), ("t", "1"), ("end", None)):
        if t in ("begin", "separate", "end"):
            e = OxmlElement("w:fldChar"); e.set(qn("w:fldCharType"), t)
        elif t == "t":
            e = OxmlElement("w:t"); e.text = txt
        else:
            e = OxmlElement("w:instrText"); e.set(qn("xml:space"), "preserve"); e.text = " %s " % txt
        run._r.append(e)


def cell_borders(cell, sz=4):
    tcPr = cell._tc.get_or_add_tcPr()
    b = tcPr.find(qn("w:tcBorders"))
    if b is None:
        b = OxmlElement("w:tcBorders"); tcPr.append(b)
    for side in ("top", "left", "bottom", "right"):
        e = b.find(qn("w:" + side))
        if e is None:
            e = OxmlElement("w:" + side); b.append(e)
        e.set(qn("w:val"), "single"); e.set(qn("w:sz"), str(sz)); e.set(qn("w:space"), "0"); e.set(qn("w:color"), "000000")


def frame_xml():
    x, y, cx, cy = Mm(20), Mm(5), Mm(185), Mm(287)
    return parse_xml(f'''<w:r xmlns:w="{W}" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
 xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape">
<w:drawing><wp:anchor distT="0" distB="0" distL="0" distR="0" simplePos="0" relativeHeight="1" behindDoc="1" locked="1" layoutInCell="1" allowOverlap="1">
<wp:simplePos x="0" y="0"/><wp:positionH relativeFrom="page"><wp:posOffset>{x}</wp:posOffset></wp:positionH>
<wp:positionV relativeFrom="page"><wp:posOffset>{y}</wp:posOffset></wp:positionV>
<wp:extent cx="{cx}" cy="{cy}"/><wp:effectExtent l="0" t="0" r="0" b="0"/><wp:wrapNone/>
<wp:docPr id="900" name="Рамка"/><wp:cNvGraphicFramePr/>
<a:graphic><a:graphicData uri="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><wps:wsp><wps:cNvSpPr/>
<wps:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="{cx}" cy="{cy}"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/>
<a:ln w="19050"><a:solidFill><a:srgbClr val="000000"/></a:solidFill></a:ln></wps:spPr><wps:bodyPr/></wps:wsp></a:graphicData></a:graphic>
</wp:anchor></w:drawing></w:r>''')


def stamp_cell(c, text="", size=8, align=WD_ALIGN_PARAGRAPH.CENTER, fld=None):
    c.vertical_alignment = WD_CELL_VERTICAL_ALIGNMENT.CENTER
    p = c.paragraphs[0]
    fmt(p, align, 0, 1.0)
    if text or fld:
        r = p.add_run(text); font(r, size, italic=True, name="Arial")
        if fld: field(r, fld)
    cell_borders(c, 8)


def stamp_table(container, widths, rows):
    t = container.add_table(rows, len(widths), Mm(sum(widths)))
    t.autofit = False
    tblPr = t._tbl.tblPr
    ind = OxmlElement("w:tblInd"); ind.set(qn("w:w"), "-283"); ind.set(qn("w:type"), "dxa"); tblPr.append(ind)
    lay = OxmlElement("w:tblLayout"); lay.set(qn("w:type"), "fixed"); tblPr.append(lay)
    mar = OxmlElement("w:tblCellMar")
    for s in ("left", "right"):
        e = OxmlElement("w:" + s); e.set(qn("w:w"), "20"); e.set(qn("w:type"), "dxa"); mar.append(e)
    tblPr.append(mar)
    for g, w in zip(t._tbl.tblGrid.findall(qn("w:gridCol")), widths):
        g.set(qn("w:w"), str(int(w * 56.7)))
    for r in t.rows:
        r.height = Mm(5); r.height_rule = WD_ROW_HEIGHT_RULE.EXACTLY
        for i, c in enumerate(r.cells):
            c.width = Mm(widths[i])
    return t


def small_stamp(footer):
    t = stamp_table(footer, [7, 10, 23, 15, 10, 110, 10], 3)
    d = t.cell(0, 5).merge(t.cell(2, 5)); n = t.cell(1, 6).merge(t.cell(2, 6))
    for r in range(3):
        for c in range(5):
            stamp_cell(t.cell(r, c), ["Изм.", "Лист", "№ докум.", "Подпись", "Дата"][c] if r == 2 else "", 7)
    stamp_cell(d, T["oboznachenie"] + " ПЗ", 16); stamp_cell(t.cell(0, 6), "Лист", 7); stamp_cell(n, "", 11, fld="PAGE")
    tail(footer)


def big_stamp(footer):
    t = stamp_table(footer, [7, 10, 23, 15, 10, 70, 15, 15, 20], 8)
    d = t.cell(0, 5).merge(t.cell(2, 8)); title = t.cell(3, 5).merge(t.cell(7, 5)); org = t.cell(5, 6).merge(t.cell(7, 8))
    roles = {3: ("Разраб.", T["student"]), 4: ("Провер.", T["rukovoditel"].split()[-1] if not T["rukovoditel"].startswith("[") else ""), 6: ("Н. контр.", T["normokontrol"]), 7: ("Утвердил", T["zav_kafedroy"])}
    for r in range(8):
        if r >= 3:
            a = t.cell(r, 0).merge(t.cell(r, 1))
            role, name = roles.get(r, ("", ""))
            stamp_cell(a, role, 7, WD_ALIGN_PARAGRAPH.LEFT); stamp_cell(t.cell(r, 2), "" if name.startswith("[") else name, 7, WD_ALIGN_PARAGRAPH.LEFT)
            stamp_cell(t.cell(r, 3)); stamp_cell(t.cell(r, 4))
        else:
            for c in range(5):
                stamp_cell(t.cell(r, c), ["Изм.", "Лист", "№ докум.", "Подпись", "Дата"][c] if r == 2 else "", 7)
    stamp_cell(d, T["oboznachenie"] + " ПЗ", 18); stamp_cell(title, T["tema_shtamp"], 9)
    for i, s in enumerate(["Лит.", "Лист", "Листов"]):
        stamp_cell(t.cell(3, 6 + i), s, 7)
    stamp_cell(t.cell(4, 6)); stamp_cell(t.cell(4, 7), "", 8, fld="PAGE"); stamp_cell(t.cell(4, 8), "", 8, fld="NUMPAGES")
    stamp_cell(org, "ДГТУ\nКафедра «%s»" % T["kafedra_kratko"], 10)
    tail(footer)


def tail(footer):
    # у ячеек-продолжений объединения границ нет; задаём их всем ячейкам
    for tc in footer._element.iter(qn("w:tc")):
        tcPr = tc.get_or_add_tcPr()
        if tcPr.find(qn("w:tcBorders")) is None:
            b = OxmlElement("w:tcBorders")
            for side in ("top", "left", "bottom", "right"):
                e = OxmlElement("w:" + side); e.set(qn("w:val"), "single"); e.set(qn("w:sz"), "8"); e.set(qn("w:space"), "0"); e.set(qn("w:color"), "000000"); b.append(e)
            tcPr.append(b)
    # Абзац после таблицы обязателен; делаем его нулевой высоты, чтобы штамп примыкал к рамке.
    for p in footer.paragraphs:
        fmt(p, WD_ALIGN_PARAGRAPH.LEFT, 0, 1.0)
        p.paragraph_format.line_spacing_rule = WD_LINE_SPACING.EXACTLY; p.paragraph_format.line_spacing = Pt(1)
    first = footer.paragraphs[0]._p
    if footer._element.index(first) == 0 and len(footer.paragraphs) > 1:
        footer._element.remove(first)


class Front:
    """Собирает листы до содержания во временный список абзацев."""
    def __init__(self, doc):
        self.doc, self.items = doc, []

    def p(self, text="", size=14, bold=False, align=WD_ALIGN_PARAGRAPH.CENTER, before=0, after=0, indent=0, spacing=1.0, left=None, hl=False):
        p = self.doc.add_paragraph()
        fmt(p, align, indent, spacing, before, after, left)
        if text:
            r = p.add_run(text); font(r, size, bold)
            if hl: r.font.highlight_color = WD_COLOR_INDEX.YELLOW
        self.items.append(p._p)
        return p

    def br(self):
        p = self.p(); p.add_run().add_break(WD_BREAK.PAGE)


def title_pages(doc):
    f = Front(doc); L = WD_ALIGN_PARAGRAPH.LEFT
    f.p("МИНИСТЕРСТВО НАУКИ И ВЫСШЕГО ОБРАЗОВАНИЯ РОССИЙСКОЙ ФЕДЕРАЦИИ", 12)
    f.p("ФЕДЕРАЛЬНОЕ ГОСУДАРСТВЕННОЕ БЮДЖЕТНОЕ", 14, True)
    f.p("ОБРАЗОВАТЕЛЬНОЕ УЧРЕЖДЕНИЕ ВЫСШЕГО ОБРАЗОВАНИЯ", 14, True)
    f.p("«ДОНСКОЙ ГОСУДАРСТВЕННЫЙ ТЕХНИЧЕСКИЙ УНИВЕРСИТЕТ»", 14, True)
    f.p("(ДГТУ)", 14, True, after=14)
    f.p("Факультет  «%s»" % T["fakultet"], 12, align=L, after=4)
    f.p("Кафедра  «%s»" % T["kafedra"], 12, align=L, after=14)
    f.p("Зав. кафедрой\t«%s»" % T["kafedra_kratko"], 12, align=L, left=Mm(85))
    f.p("_______________\t%s" % T["zav_kafedroy"], 12, align=L, left=Mm(85), before=6)
    f.p("«____» ___________ %s г." % T["god"], 12, align=L, left=Mm(85), before=6, after=22)
    f.p("ВЫПУСКНАЯ КВАЛИФИКАЦИОННАЯ РАБОТА", 14, True)
    f.p("(бакалаврская работа)", 13, True, before=4, after=14)
    f.p("Тема: «%s»" % T["tema"].upper(), 13, after=12)
    f.p("Направление подготовки    %s" % T["napravlenie"], 12, align=L, after=8)
    f.p("Направленность  %s" % T["napravlennost"], 12, align=L, after=8)
    f.p("Обозначение ВКР    %s\t\tГруппа  %s" % (T["oboznachenie"], T["gruppa"]), 12, align=L, after=14)
    for role, name in (("Обучающийся", T["student"]), ("Руководитель ВКР", T["rukovoditel"])):
        sign(f, role, name)
    f.p("Консультанты по разделам:", 12, align=L, before=10)
    for role, name in (("Безопасность и экологичность", T["konsultant_bzhd"]), ("Экономическое обоснование", T["konsultant_ekonomika"]), ("Нормоконтроль", T["normokontrol"])):
        sign(f, role, name)
    f.p("Ростов-на-Дону", 12, before=40)
    f.p(T["god"], 12)
    f.br()
    f.p("Задание на выпускную квалификационную работу", 14, True, after=14)
    f.p("[Вкладывается бланк задания, выданный кафедрой и подписанный руководителем. Этот лист заменить.]", 14, hl=True)
    return f


def sign(f, role, name):
    p = f.p(size=12, align=WD_ALIGN_PARAGRAPH.LEFT, before=8)
    ts = p.paragraph_format.tab_stops
    ts.add_tab_stop(Mm(75)); ts.add_tab_stop(Mm(120))
    font(p.add_run("%s\t______________\t%s" % (role, name)), 12)
    q = f.p(size=9, align=WD_ALIGN_PARAGRAPH.LEFT)
    q.paragraph_format.tab_stops.add_tab_stop(Mm(80))
    font(q.add_run("\tподпись, дата"), 9)


def style_body(doc):
    body = doc.element.body
    # маркеры списков — тире
    num = doc.part.numbering_part.element
    for lvl in num.iter(qn("w:lvlText")):
        if lvl.get(qn("w:val")) in ("•", "–", "⁃", "◦", "‣", "", "o", "§"):
            lvl.set(qn("w:val"), "–")
    for rf in list(num.iter(qn("w:rFonts"))):
        rf.getparent().remove(rf)
    heads = []
    in_app = False
    for p in doc.paragraphs:
        st = p.style.name
        text = p.text.strip()
        has_math = p._p.find(".//" + qn("m:oMathPara")) is not None or (p._p.find(".//" + qn("m:oMath")) is not None and not re.search(r"[а-яА-Я]{3}", re.sub(r"\s", "", "".join(r.text for r in p.runs))))
        has_img = p._p.find(".//" + qn("w:drawing")) is not None
        if st.startswith("Heading"):
            lvl = int(st[-1])
            numbered = bool(re.match(r"\d", text))
            if text.startswith("Приложение"): in_app = True
            fmt(p, WD_ALIGN_PARAGRAPH.LEFT if numbered else WD_ALIGN_PARAGRAPH.CENTER, Mm(12.5) if numbered else 0, 1.5, 0 if lvl == 1 else 18, 14)
            p.paragraph_format.keep_with_next = True
            p.paragraph_format.page_break_before = lvl == 1
            for r in p.runs:
                font(r, 16 if lvl == 1 else 14, True, False); r.font.color.rgb = None
            p.style = doc.styles["Normal"]
            ol = OxmlElement("w:outlineLvl"); ol.set(qn("w:val"), str(lvl - 1)); p._p.get_or_add_pPr().append(ol)
            heads.append((lvl, text, p))
        elif st == "Source Code":
            fmt(p, WD_ALIGN_PARAGRAPH.LEFT, 0, 1.0, 0, 8)
            for r in p.runs: font(r, 8 if in_app else 10, name="Courier New")
        elif has_img:
            fmt(p, WD_ALIGN_PARAGRAPH.CENTER, 0, 1.0, 8, 0); p.paragraph_format.keep_with_next = True
        elif st == "Image Caption":
            fmt(p, WD_ALIGN_PARAGRAPH.CENTER, 0, 1.5, 4, 10)
            for r in p.runs: font(r, 14, False, False)
        elif st == "Block Text":
            fmt(p, WD_ALIGN_PARAGRAPH.JUSTIFY, 0, 1.0, 0, 10)
            for r in p.runs:
                font(r, 12); r.font.highlight_color = WD_COLOR_INDEX.YELLOW
        elif text.startswith("FORMULA"):
            fmt(p, WD_ALIGN_PARAGRAPH.LEFT, 0, 1.5, 6, 6)
            ts = p.paragraph_format.tab_stops
            ts.add_tab_stop(int(TEXT_W / 2), WD_TAB_ALIGNMENT.CENTER); ts.add_tab_stop(TEXT_W, WD_TAB_ALIGNMENT.RIGHT)
            for r in p.runs:
                for mark in ("FORMULA", "FNUM"):
                    if mark in r.text:
                        rest = r.text.replace(mark, "").strip()
                        r.text = ""; r.add_tab(); r.add_text(rest)
                font(r, 14)
        elif has_math:
            fmt(p, WD_ALIGN_PARAGRAPH.CENTER, 0, 1.5, 6, 6)
        elif re.match(r"(Таблица|Листинг) [\dА-Я]+\.\d+ –", text):
            fmt(p, WD_ALIGN_PARAGRAPH.LEFT, 0, 1.5, 8, 2); p.paragraph_format.keep_with_next = True
            for r in p.runs: font(r, 14)
        else:
            is_list = p._p.find(qn("w:pPr")) is not None and p._p.pPr.find(qn("w:numPr")) is not None
            src = re.match(r"\d+\. ", text) and any(h[1].startswith("Перечень") for h in heads) and not in_app
            fmt(p, WD_ALIGN_PARAGRAPH.JUSTIFY, Mm(12.5) if not is_list else None, 1.5)
            if is_list:
                p.paragraph_format.left_indent = Mm(12.5); p.paragraph_format.first_line_indent = Mm(0)
            for r in p.runs:
                mono = r.style is not None and r.style.name == "Verbatim Char"
                font(r, 12 if mono else 14, name="Courier New" if mono else FONT)
        if st != "Normal" and not st.startswith("Heading"):
            p.style = doc.styles["Normal"]
    for t in doc.tables:
        ncol = len(t._tbl.find(qn("w:tr")).findall(qn("w:tc")))
        size = 12 if ncol <= 4 else 11 if ncol == 5 else 10
        tblPr = t._tbl.tblPr
        for tag in ("w:tblW", "w:tblLayout", "w:tblStyle", "w:tblLook"):
            for e in tblPr.findall(qn(tag)): tblPr.remove(e)
        total = int(TEXT_W / 635) - 20
        w = OxmlElement("w:tblW"); w.set(qn("w:w"), str(total)); w.set(qn("w:type"), "dxa"); tblPr.insert(0, w)
        lay = OxmlElement("w:tblLayout"); lay.set(qn("w:type"), "fixed"); tblPr.append(lay)
        nxt = t._tbl.getnext()
        if nxt is not None and nxt.tag == qn("w:p"):
            sp = nxt.get_or_add_pPr().find(qn("w:spacing"))
            if sp is None:
                sp = OxmlElement("w:spacing"); nxt.get_or_add_pPr().append(sp)
            sp.set(qn("w:before"), "200")
        # ширина столбца — по самому длинному тексту в нём, в разумных пределах
        rows = [[tc for tc in tr.findall(qn("w:tc"))] for tr in t._tbl.findall(qn("w:tr"))]
        txt = lambda tc: "".join(x.text or "" for x in tc.iter(qn("w:t")))
        n = len(rows[0])
        cols = [[txt(r[i]) for r in rows if i < len(r)] for i in range(n)]
        wt = [min(max([len(x) for x in col] + [1.6 * len(w) + 2 for x in col for w in re.split(r"[\s/,-]+", x)] + [6]), 42) for col in cols]
        cw = [int(total * x / sum(wt)) for x in wt]
        grid = t._tbl.tblGrid
        for g in grid.findall(qn("w:gridCol")): grid.remove(g)
        for x in cw:
            g = OxmlElement("w:gridCol"); g.set(qn("w:w"), str(x)); grid.append(g)
        for row in t.rows:
            for c, x in zip(row.cells, cw):
                tcPr = c._tc.get_or_add_tcPr()
                for e in tcPr.findall(qn("w:tcW")): tcPr.remove(e)
                e = OxmlElement("w:tcW"); e.set(qn("w:w"), str(x)); e.set(qn("w:type"), "dxa"); tcPr.insert(0, e)
        for ri, row in enumerate(t.rows):
            for c in row.cells:
                cell_borders(c)
                for p in c.paragraphs:
                    fmt(p, WD_ALIGN_PARAGRAPH.CENTER if ri == 0 else WD_ALIGN_PARAGRAPH.LEFT, 0, 1.0)
                    p.style = doc.styles["Normal"]
                    for r in p.runs:
                        mono = r.style is not None and r.style.name == "Verbatim Char"
                        font(r, size - 1 if mono else size, name="Courier New" if mono else FONT)
    for sh in doc.inline_shapes:
        k = min(1.0, Mm(168) / sh.width, Mm(200) / sh.height)
        sh.width, sh.height = Emu(int(sh.width * k)), Emu(int(sh.height * k))
    return heads


def build(out, pages=None, total="000"):
    ann, body, figs, tables = source()
    def pl(n, one, few, many):
        return "%d %s" % (n, one if n % 10 == 1 and n % 100 != 11 else few if 2 <= n % 10 <= 4 and not 12 <= n % 100 <= 14 else many)
    ann = ann.replace("{{PAGES}} страниц", pl(int(total), "страницу", "страницы", "страниц")).replace("{{FIGS}} рисунков", pl(figs, "рисунок", "рисунка", "рисунков")).replace("{{TABLES}} таблиц", pl(tables, "таблицу", "таблицы", "таблиц"))
    ann = ann.replace("{{PAGES}}", str(total)).replace("{{FIGS}}", str(figs)).replace("{{TABLES}}", str(tables))
    tmp = pathlib.Path(tempfile.mkdtemp())
    pandoc(ann + "\n\n# Содержание\n\nTOCMARK\n\n" + body, tmp / "b.docx")
    doc = Document(str(tmp / "b.docx"))
    st = doc.styles["Normal"]; st.font.name = FONT; st.font.size = Pt(14)
    st.element.get_or_add_rPr().get_or_add_rFonts().set(qn("w:eastAsia"), FONT)
    heads = style_body(doc)
    body_el = doc.element.body
    sect = doc.sections[0]
    sect.page_width, sect.page_height = Mm(210), Mm(297)
    sect.left_margin, sect.right_margin, sect.top_margin, sect.bottom_margin = Mm(25), Mm(10), Mm(15), Mm(27)
    sect.header_distance, sect.footer_distance = Mm(5), Mm(5)
    # листы до содержания: отдельный раздел без рамки
    toc_head = next(h for h in heads if h[1] == "Содержание")[2]
    secA = copy.deepcopy(body_el.sectPr)
    for e in list(secA):
        if e.tag in (qn("w:headerReference"), qn("w:footerReference"), qn("w:titlePg")): secA.remove(e)
    for a, v in (("w:left", Mm(25)), ("w:right", Mm(15)), ("w:top", Mm(20)), ("w:bottom", Mm(20))):
        secA.find(qn("w:pgMar")).set(qn(a), str(int(v / 635)))
    front = title_pages(doc)
    first = body_el[0]
    for el in front.items: first.addprevious(el)
    prev = toc_head._p.getprevious()
    prev.get_or_add_pPr().append(secA)
    toc_head.paragraph_format.page_break_before = False
    for h in heads:
        if h[1] in ("Аннотация",): h[2].paragraph_format.page_break_before = True
    # рамка и штампы
    s = doc.sections[-1]
    s.different_first_page_header_footer = True
    for hdr in (s.header, s.first_page_header):
        hdr.is_linked_to_previous = False
        p = hdr.paragraphs[0]; fmt(p, WD_ALIGN_PARAGRAPH.LEFT, 0, 1.0)
        p.paragraph_format.line_spacing_rule = WD_LINE_SPACING.EXACTLY; p.paragraph_format.line_spacing = Pt(1)
        p._p.append(frame_xml())
    s.footer.is_linked_to_previous = False; s.first_page_footer.is_linked_to_previous = False
    small_stamp(s.footer); big_stamp(s.first_page_footer)
    # содержание
    mark = next(p for p in doc.paragraphs if p.text.strip() == "TOCMARK")
    idx = 0
    for lvl, text, hp in heads:
        if text in ("Аннотация", "Abstract", "Содержание"): continue
        idx += 1
        key = "@%03d@" % idx
        if pages is None:
            r = hp.add_run(key); font(r, 1); r.font.color.rgb = None
        p = doc.add_paragraph(); mark._p.addprevious(p._p)
        fmt(p, WD_ALIGN_PARAGRAPH.LEFT, 0, 1.5, left=Mm([0, 0, 5, 12.5][lvl]))
        p.paragraph_format.tab_stops.add_tab_stop(TEXT_W, WD_TAB_ALIGNMENT.RIGHT, WD_TAB_LEADER.DOTS)
        font(p.add_run("%s\t%s" % (text, pages[key] if pages else "000")), 14)
    mark._p.getparent().remove(mark._p)
    doc.core_properties.title = T["tema"]; doc.core_properties.author = ""
    doc.save(str(out))


def to_pdf(docx):
    subprocess.run(["soffice", "--headless", "--convert-to", "pdf", "--outdir", str(docx.parent), str(docx)], check=True, capture_output=True)
    return docx.with_suffix(".pdf")


def main():
    tmp = pathlib.Path(tempfile.mkdtemp()) / "zapiska.docx"
    build(tmp)
    pdf = to_pdf(tmp)
    txt = subprocess.run(["pdftotext", "-layout", str(pdf), "-"], capture_output=True, check=True).stdout.decode()
    pages, total = {}, 0
    for n, page in enumerate(txt.split("\f"), 1):
        if page.strip(): total = n
        for k in re.findall(r"@\d{3}@", page): pages.setdefault(k, n)
    out = DIP / "zapiska.docx"
    build(out, pages, total)
    to_pdf(out)
    print("страниц:", total, "| заголовков в содержании:", len(pages))


if __name__ == "__main__":
    main()
