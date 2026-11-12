"""Tiện ích dựng báo cáo .docx theo bố cục báo cáo bài tập lớn (A4, Times New Roman 13)."""
from docx import Document
from docx.enum.section import WD_SECTION
from docx.enum.table import WD_TABLE_ALIGNMENT
from docx.enum.text import WD_ALIGN_PARAGRAPH, WD_BREAK
from docx.oxml import OxmlElement
from docx.oxml.ns import qn
from docx.shared import Cm, Pt, RGBColor

FONT = "Times New Roman"
CODE_FONT = "Consolas"


def set_style_font(style, name, size=None, bold=None, italic=None, color=None):
    font = style.font
    font.name = name
    if size is not None:
        font.size = Pt(size)
    if bold is not None:
        font.bold = bold
    if italic is not None:
        font.italic = italic
    font.color.rgb = RGBColor(0, 0, 0) if color is None else color
    rpr = style.element.get_or_add_rPr()
    rfonts = rpr.find(qn("w:rFonts"))
    if rfonts is None:
        rfonts = OxmlElement("w:rFonts")
        rpr.insert(0, rfonts)
    for attr in ("w:asciiTheme", "w:hAnsiTheme", "w:eastAsiaTheme", "w:cstheme"):
        if rfonts.get(qn(attr)) is not None:
            del rfonts.attrib[qn(attr)]
    for attr in ("w:ascii", "w:hAnsi", "w:eastAsia", "w:cs"):
        rfonts.set(qn(attr), name)


def shade(element_pr, fill):
    shd = OxmlElement("w:shd")
    shd.set(qn("w:val"), "clear")
    shd.set(qn("w:color"), "auto")
    shd.set(qn("w:fill"), fill)
    element_pr.append(shd)


class Report:
    def __init__(self):
        self.doc = Document()
        self.fig_no = 0
        self.tab_no = 0
        self.chapter = 0
        self.headings = []  # (level, text) để dựng mục lục tĩnh dự phòng
        self.figures = []
        self.tables = []
        self._setup()

    # ------------------------------------------------------------------ setup
    def _setup(self):
        doc = self.doc
        section = doc.sections[0]
        section.page_width = Cm(21.0)
        section.page_height = Cm(29.7)
        section.left_margin = Cm(3.0)
        section.right_margin = Cm(2.0)
        section.top_margin = Cm(2.2)
        section.bottom_margin = Cm(2.2)
        section.different_first_page_header_footer = True

        styles = doc.styles
        normal = styles["Normal"]
        set_style_font(normal, FONT, 13)
        normal.paragraph_format.space_after = Pt(0)
        normal.paragraph_format.line_spacing = 1.3

        body = styles["Body Text"]
        set_style_font(body, FONT, 13)
        pf = body.paragraph_format
        pf.alignment = WD_ALIGN_PARAGRAPH.JUSTIFY
        pf.first_line_indent = Cm(1.0)
        pf.line_spacing = 1.3
        pf.space_after = Pt(6)
        pf.space_before = Pt(0)

        h1 = styles["Heading 1"]
        set_style_font(h1, FONT, 14, bold=True)
        h1.paragraph_format.alignment = WD_ALIGN_PARAGRAPH.CENTER
        h1.paragraph_format.space_before = Pt(0)
        h1.paragraph_format.space_after = Pt(14)
        h1.paragraph_format.page_break_before = True
        h1.paragraph_format.keep_with_next = True
        h2 = styles["Heading 2"]
        set_style_font(h2, FONT, 13, bold=True)
        h2.paragraph_format.space_before = Pt(12)
        h2.paragraph_format.space_after = Pt(6)
        h2.paragraph_format.keep_with_next = True
        h3 = styles["Heading 3"]
        set_style_font(h3, FONT, 13, bold=True, italic=True)
        h3.paragraph_format.space_before = Pt(8)
        h3.paragraph_format.space_after = Pt(4)
        h3.paragraph_format.keep_with_next = True

        for name in ("List Bullet", "List Number"):
            style = styles[name]
            set_style_font(style, FONT, 13)
            style.paragraph_format.alignment = WD_ALIGN_PARAGRAPH.JUSTIFY
            style.paragraph_format.line_spacing = 1.3
            style.paragraph_format.space_after = Pt(3)

        caption = styles["Caption"]
        set_style_font(caption, FONT, 12, bold=False, italic=False)
        caption.paragraph_format.alignment = WD_ALIGN_PARAGRAPH.CENTER
        caption.paragraph_format.space_before = Pt(4)
        caption.paragraph_format.space_after = Pt(10)
        caption.paragraph_format.line_spacing = 1.1

        from docx.enum.style import WD_STYLE_TYPE

        code = styles.add_style("Code", WD_STYLE_TYPE.PARAGRAPH)
        code.base_style = styles["Normal"]
        set_style_font(code, CODE_FONT, 8.5)
        code.paragraph_format.line_spacing = 1.0
        code.paragraph_format.left_indent = Cm(0.3)
        code.paragraph_format.space_after = Pt(0)
        code.paragraph_format.alignment = WD_ALIGN_PARAGRAPH.LEFT
        shade(code.element.get_or_add_pPr(), "F2F2F2")

        cell = styles.add_style("TableText", WD_STYLE_TYPE.PARAGRAPH)
        cell.base_style = styles["Normal"]
        set_style_font(cell, FONT, 11.5)
        cell.paragraph_format.line_spacing = 1.1
        cell.paragraph_format.space_after = Pt(2)
        cell.paragraph_format.space_before = Pt(2)
        cell.paragraph_format.alignment = WD_ALIGN_PARAGRAPH.LEFT

        special = styles.add_style("Special", WD_STYLE_TYPE.PARAGRAPH)
        special.base_style = styles["Normal"]
        set_style_font(special, FONT, 14, bold=True)
        special.paragraph_format.alignment = WD_ALIGN_PARAGRAPH.CENTER
        special.paragraph_format.page_break_before = True
        special.paragraph_format.space_after = Pt(14)

        toc_style = styles.add_style("TOCEntry", WD_STYLE_TYPE.PARAGRAPH)
        toc_style.base_style = styles["Normal"]
        set_style_font(toc_style, FONT, 13)
        toc_style.paragraph_format.line_spacing = 1.2

        self._footer(section)

    def _footer(self, section):
        paragraph = section.footer.paragraphs[0]
        paragraph.alignment = WD_ALIGN_PARAGRAPH.CENTER
        self.field(paragraph, "PAGE", "1")
        for run in paragraph.runs:
            run.font.name = FONT
            run.font.size = Pt(12)

    # ---------------------------------------------------------------- fields
    @staticmethod
    def field(paragraph, instruction, cached="", bold=None):
        def fld(kind):
            run = paragraph.add_run()
            char = OxmlElement("w:fldChar")
            char.set(qn("w:fldCharType"), kind)
            run._r.append(char)
            return run

        fld("begin")
        run = paragraph.add_run()
        instr = OxmlElement("w:instrText")
        instr.set(qn("xml:space"), "preserve")
        instr.text = " %s " % instruction
        run._r.append(instr)
        fld("separate")
        result = paragraph.add_run(cached)
        if bold is not None:
            result.bold = bold
        fld("end")
        return result

    # ----------------------------------------------------------------- text
    def special(self, text):
        return self.doc.add_paragraph(text, style="Special")

    def plain(self, text, align=None, bold=False, size=None, italic=False, space_after=0, space_before=0,
              indent=None):
        paragraph = self.doc.add_paragraph()
        run = paragraph.add_run(text)
        run.bold = bold
        run.italic = italic
        if size:
            run.font.size = Pt(size)
        if align is not None:
            paragraph.alignment = align
        paragraph.paragraph_format.space_after = Pt(space_after)
        paragraph.paragraph_format.space_before = Pt(space_before)
        if indent is not None:
            paragraph.paragraph_format.left_indent = Cm(indent)
        return paragraph

    def page_break(self):
        paragraph = self.doc.add_paragraph()
        paragraph.add_run().add_break(WD_BREAK.PAGE)

    def h1(self, text):
        paragraph = self.doc.add_heading(text, level=1)
        self.headings.append((1, text))
        return paragraph

    def chapter_title(self, text):
        self.chapter += 1
        self.fig_no = 0
        self.tab_no = 0
        return self.h1("CHƯƠNG %d: %s" % (self.chapter, text))

    def h2(self, text):
        self.headings.append((2, text))
        return self.doc.add_heading(text, level=2)

    def h3(self, text):
        self.headings.append((3, text))
        return self.doc.add_heading(text, level=3)

    def _runs(self, paragraph, text):
        """Hỗ trợ **đậm** trong văn bản."""
        parts = text.split("**")
        for index, part in enumerate(parts):
            if not part:
                continue
            run = paragraph.add_run(part)
            if index % 2 == 1:
                run.bold = True

    def p(self, text, indent=True):
        paragraph = self.doc.add_paragraph(style="Body Text")
        if not indent:
            paragraph.paragraph_format.first_line_indent = Cm(0)
        self._runs(paragraph, text)
        return paragraph

    def bullets(self, items):
        for item in items:
            paragraph = self.doc.add_paragraph(style="List Bullet")
            self._runs(paragraph, item)

    def numbered(self, items):
        for index, item in enumerate(items, 1):
            paragraph = self.doc.add_paragraph(style="Body Text")
            paragraph.paragraph_format.first_line_indent = Cm(-0.7)
            paragraph.paragraph_format.left_indent = Cm(1.4)
            self._runs(paragraph, "%d. %s" % (index, item))

    def lead(self, text):
        """Dòng dẫn kiểu 'Quy trình thực hiện:' in đậm."""
        paragraph = self.doc.add_paragraph(style="Body Text")
        paragraph.paragraph_format.first_line_indent = Cm(0)
        paragraph.paragraph_format.keep_with_next = True
        run = paragraph.add_run(text)
        run.bold = True
        return paragraph

    def code(self, text, caption=None):
        lines = text.strip("\n").split("\n")
        for index, line in enumerate(lines):
            paragraph = self.doc.add_paragraph(style="Code")
            paragraph.add_run(line if line else " ")
            if index < len(lines) - 1:
                paragraph.paragraph_format.keep_with_next = True
        spacer = self.doc.add_paragraph()
        spacer.paragraph_format.space_after = Pt(4)
        spacer.paragraph_format.line_spacing = 0.6

    # -------------------------------------------------------------- figures
    def figure(self, path, caption, width_cm=15.0):
        paragraph = self.doc.add_paragraph()
        paragraph.alignment = WD_ALIGN_PARAGRAPH.CENTER
        paragraph.paragraph_format.keep_with_next = True
        paragraph.paragraph_format.space_before = Pt(6)
        paragraph.paragraph_format.space_after = Pt(0)
        paragraph.add_run().add_picture(path, width=Cm(width_cm))
        self.fig_no += 1
        label = "Hình %d.%d" % (self.chapter, self.fig_no)
        cap = self.doc.add_paragraph(style="Caption")
        cap.add_run("Hình %d." % self.chapter)
        self.field(cap, "SEQ Hình \\* ARABIC \\s 1", str(self.fig_no))
        cap.add_run(" %s" % caption)
        self.figures.append("%s %s" % (label, caption))

    def table(self, header, rows, widths, caption=None, align_first_left=True):
        if caption:
            self.tab_no += 1
            cap = self.doc.add_paragraph(style="Caption")
            cap.paragraph_format.keep_with_next = True
            cap.paragraph_format.space_after = Pt(4)
            cap.add_run("Bảng %d." % self.chapter)
            self.field(cap, "SEQ Bảng \\* ARABIC \\s 1", str(self.tab_no))
            cap.add_run(" %s" % caption)
            self.tables.append("Bảng %d.%d %s" % (self.chapter, self.tab_no, caption))
        table = self.doc.add_table(rows=1, cols=len(header))
        table.style = "Table Grid"
        table.alignment = WD_TABLE_ALIGNMENT.CENTER
        table.autofit = False
        # độ rộng cột
        for index, width in enumerate(widths):
            table.columns[index].width = Cm(width)
        head = table.rows[0]
        tr_pr = head._tr.get_or_add_trPr()
        repeat = OxmlElement("w:tblHeader")
        repeat.set(qn("w:val"), "true")
        tr_pr.append(repeat)
        for index, text in enumerate(header):
            cell = head.cells[index]
            cell.width = Cm(widths[index])
            cell.paragraphs[0].style = "TableText"
            run = cell.paragraphs[0].add_run(text)
            run.bold = True
            shade(cell._tc.get_or_add_tcPr(), "D9D9D9")
        for row in rows:
            cells = table.add_row().cells
            tr_pr = table.rows[-1]._tr.get_or_add_trPr()
            cant = OxmlElement("w:cantSplit")
            cant.set(qn("w:val"), "true")
            tr_pr.append(cant)
            for index, text in enumerate(row):
                cells[index].width = Cm(widths[index])
                cells[index].paragraphs[0].style = "TableText"
                self._runs(cells[index].paragraphs[0], str(text))
        if len(rows) <= 9:  # giữ cả bảng nhỏ trên cùng một trang
            for tr in table.rows[:-1]:
                for cell in tr.cells:
                    for paragraph in cell.paragraphs:
                        paragraph.paragraph_format.keep_with_next = True
        after = self.doc.add_paragraph()
        after.paragraph_format.space_after = Pt(6)
        after.paragraph_format.line_spacing = 0.8
        return table

    # ----------------------------------------------------------------- toc
    def toc(self, instruction, placeholder):
        paragraph = self.doc.add_paragraph(style="TOCEntry")
        self.field(paragraph, instruction, placeholder)

    def save(self, path):
        self.doc.save(path)
