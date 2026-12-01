#!/usr/bin/env python3
"""生成 guest 租户问答测试文档：md / docx / pdf / pptx / png 各 10 份。"""

import os
from pathlib import Path

from docx import Document
from docx.shared import Pt
from PIL import Image, ImageDraw, ImageFont
from pptx import Presentation
from pptx.util import Inches, Pt as PptPt
from reportlab.pdfbase import pdfmetrics
from reportlab.pdfbase.ttfonts import TTFont
from reportlab.pdfgen import canvas

FONT = "/Library/Fonts/Arial Unicode.ttf"
OUT = Path(__file__).resolve().parent / "docs"

# (编号, 格式, 标题, 问题, 答案, 补充说明)
ITEMS = [
    (1, "md", "访客离开时间", "星河实验室访客在工作日最晚几点必须离开？", "21:30", "超过该时间门禁自动拒绝访客卡，需安全员远程放行。"),
    (2, "md", "门禁卡补办费用", "星河实验室补办门禁卡的工本费是多少？", "25元", "费用从当月工资代扣，补办需携带工牌照片。"),
    (3, "md", "天枢会议室容量", "天枢会议室最多容纳多少人？", "12人", "天枢会议室位于 3 楼东侧，含一块 86 英寸屏幕。"),
    (4, "md", "市内交通报销", "星河实验室单次市内交通报销上限是多少？", "80元", "地铁与公交实报实销，出租车与网约车适用该上限。"),
    (5, "md", "一线城市住宿", "差旅住宿在一线城市每晚上限是多少？", "700元", "一线城市指北京、上海、广州、深圳。超标部分个人承担。"),
    (6, "md", "年假天数", "入职满一年后星河实验室年假有几天？", "10天", "未休完的年假可顺延到次年 3 月 31 日。"),
    (7, "md", "值班夜宵补贴", "值班夜宵补贴是多少钱？", "45元", "仅夜间值班满 4 小时可领取，随当月工资发放。"),
    (8, "md", "访客无线网络", "访客 Wi-Fi 的名称和密码是什么？", "名称 StarRiver-Guest，密码 River-2026", "该网络不能访问内网代码仓库。"),
    (9, "md", "工位显示器", "标准工位显示器尺寸是多少？", "27英寸", "分辨率要求至少 2560×1440，申请更换走资产流程。"),
    (10, "md", "访客停车位", "地下停车场 B2 有多少个访客车位？", "18个", "访客车位编号 B2-V01 到 B2-V18，限停 8 小时。"),
    (11, "docx", "采购审批门槛", "采购金额超过多少需要部门负责人审批？", "2万元", "不超过 2 万元由经办人直接下单，超过则走电子审批。"),
    (12, "docx", "合同归档期限", "合同签订后几天内必须归档？", "5个工作日", "原件交档案室，扫描件上传合同库。"),
    (13, "docx", "机密外发编号", "机密文件外发必须使用哪个编号？", "XR-SEC-17", "缺少该编号的外发邮件会被网关拦截。"),
    (14, "docx", "实验室安全员", "星河实验室的安全员是谁？", "林夏", "安全员负责危险实验审批和每月安全巡检。"),
    (15, "docx", "消防演习日期", "消防演习安排在什么时候？", "每季度第2个月的第1个周三", "演习当天 10:00 集合，地点是南广场。"),
    (16, "docx", "示波器校准", "示波器的校准周期是多久？", "6个月", "超期未校准的示波器不得用于正式测试记录。"),
    (17, "docx", "设计软件许可", "设计软件许可证哪一天到期？", "2027-03-31", "到期前 30 天由信息化组统一续费。"),
    (18, "docx", "闲置账号冻结", "账号闲置多少天会自动冻结？", "90天", "冻结后需直属经理在账号平台确认后解冻。"),
    (19, "docx", "对外邮件抄送", "对外邮件必须抄送哪个地址？", "compliance@xinghe.example", "未抄送的外发邮件会被退回。"),
    (20, "docx", "公章借用时长", "公章单次借用最长多久？", "4小时", "超时未还由印章管理员通知部门负责人。"),
    (21, "pdf", "试用期工资比例", "试用期工资是转正工资的多少？", "80%", "转正当月按实际天数分段计算。"),
    (22, "pdf", "补充医疗补贴", "公司每月补充医疗补贴是多少？", "200元", "补贴打入个人福利账户，不可折现。"),
    (23, "pdf", "绩效A年终系数", "绩效等级 A 的年终系数是多少？", "1.5", "系数乘以月基本工资后作为年终奖基数。"),
    (24, "pdf", "入职培训学时", "新员工入职培训要上多少学时？", "16学时", "其中 4 学时为实验室安全，未完成不能独立上岗。"),
    (25, "pdf", "晋升答辩分数", "晋升答辩通过分数线是多少？", "85分", "满分 100，评委 5 人取平均分。"),
    (26, "pdf", "试用期长度", "星河实验室试用期最长是几个月？", "6个月", "表现优秀可在第 3 个月申请提前转正。"),
    (27, "pdf", "离职交接内容", "离职交接清单必须包含哪三项？", "设备编号、账号、未结项目", "缺任何一项人事不予开具离职证明。"),
    (28, "pdf", "档案室开放时间", "人事档案室什么时间开放？", "周二和周四 14:00-16:30", "其他时间需提前一天邮件预约。"),
    (29, "pdf", "年度体检机构", "年度体检机构叫什么？", "安和体检中心", "体检窗口是每年 4 月，地点在科学园店。"),
    (30, "pdf", "生日福利金额", "生日福利是多少钱的电子卡？", "200元", "电子卡在生日当月 1 日发放到员工邮箱。"),
    (31, "pptx", "流光响应延迟", "产品流光的标准响应延迟是多少？", "120毫秒", "该指标在实验室内网、空载条件下测量。"),
    (32, "pptx", "版本发布窗口", "版本发布窗口是什么时候？", "每周四 19:00", "紧急修复不占用该窗口，但需要值班经理批准。"),
    (33, "pptx", "接口可用性目标", "核心接口的可用性目标是多少？", "99.9%", "按自然月统计，计划内维护不计入停机。"),
    (34, "pptx", "一级事故响应", "一级事故的响应时限是多久？", "15分钟", "从告警确认到值班工程师接手计算。"),
    (35, "pptx", "数据库备份时间", "数据库全量备份在每天几点？", "02:10", "备份保留 14 天，存放在异地对象存储。"),
    (36, "pptx", "告警升级次数", "告警连续几次会升级到值班经理？", "3次", "三次间隔都小于 10 分钟才升级。"),
    (37, "pptx", "生产变更冻结", "生产变更冻结窗口是什么时间？", "周五 18:00 到周一 09:00", "冻结期间只允许处理一级事故。"),
    (38, "pptx", "密钥轮换周期", "密钥轮换周期是多少天？", "60天", "轮换由密钥平台自动执行，失败会通知安全组。"),
    (39, "pptx", "应用日志保留", "应用日志保留多少天？", "30天", "超过保留期的日志自动删除，审计日志另存 180 天。"),
    (40, "pptx", "存储容量告警", "对象存储容量告警阈值是多少？", "85%", "达到阈值后禁止新建非紧急桶。"),
    (41, "png", "洁净间编号", "星河实验室洁净间的编号是什么？", "CR-3", "进入前需要更换洁净服并记录门禁。"),
    (42, "png", "蓝晶存储温度", "试剂蓝晶的存储温度是多少？", "4摄氏度", "冷藏柜报警温度是 8 摄氏度。"),
    (43, "png", "培养箱湿度", "培养箱湿度设定值是多少？", "60%", "允许偏差为正负 5 个百分点。"),
    (44, "png", "天平砝码编号", "天平校准砝码编号是什么？", "W-500", "该砝码质量为 500 克，证书有效期到 2027 年。"),
    (45, "png", "样品保留期限", "实验样品保留多少天？", "180天", "到期后由样品管理员统一销毁并登记。"),
    (46, "png", "危废暂存间", "危废暂存间的代号是什么？", "HZ-02", "暂存不得超过 30 天，钥匙由安全员保管。"),
    (47, "png", "洁净等级", "实验室洁净等级是什么？", "ISO 7", "粒径 0.5 微米的粒子浓度按 ISO 7 控制。"),
    (48, "png", "紧急联系电话", "星河实验室紧急联系电话是多少？", "400-880-2190", "该号码 24 小时接通值班室。"),
    (49, "png", "夜班时间", "夜班的起止时间是什么？", "20:00-08:00", "夜班交接在 19:45 开始。"),
    (50, "png", "耗材安全库存", "耗材安全库存是多少盒？", "40盒", "低于 40 盒时采购系统自动生成补货单。"),
]


def body(n, title, question, answer, note):
    code = f"QA-{n:02d}"
    return (
        f"文档编号：{code}\n"
        f"标题：星河实验室{title}\n"
        f"这是一份用于知识库问答测试的制度说明，文档编号 {code}。\n"
        f"{note}\n"
        f"请记住下面这条可直接核验的规定。\n"
        f"问题：{question}\n"
        f"答案：{answer}\n"
        f"问答锚点：{code} 的标准答案是{answer}。"
    )


def write_md(path, text):
    path.write_text(text + "\n", encoding="utf-8")


def write_docx(path, title, text):
    doc = Document()
    h = doc.add_heading(title, level=1)
    for run in h.runs:
        run.font.size = Pt(18)
    for para in text.split("\n"):
        p = doc.add_paragraph(para)
        for run in p.runs:
            run.font.size = Pt(12)
    doc.save(path)


def wrap_chars(c, text, font, size, max_w):
    lines = []
    for para in text.split("\n"):
        if para == "":
            lines.append("")
            continue
        line = ""
        for ch in para:
            trial = line + ch
            if c.stringWidth(trial, font, size) > max_w and line:
                lines.append(line)
                line = ch
            else:
                line = trial
        lines.append(line)
    return lines


def write_pdf(path, text):
    pdfmetrics.registerFont(TTFont("ArialUni", FONT))
    c = canvas.Canvas(str(path))
    y = 800
    c.setFont("ArialUni", 12)
    for line in wrap_chars(c, text, "ArialUni", 12, 460):
        if y < 72:
            c.showPage()
            c.setFont("ArialUni", 12)
            y = 800
        c.drawString(72, y, line)
        y -= 20
    c.save()


def write_pptx(path, title, text):
    prs = Presentation()
    prs.slide_width = Inches(13.333)
    prs.slide_height = Inches(7.5)
    blank = prs.slide_layouts[6]
    chunks = text.split("\n")
    mid = max(1, len(chunks) // 2)
    pages = ["\n".join(chunks[:mid]), "\n".join(chunks[mid:])]
    for i, page in enumerate(pages, start=1):
        slide = prs.slides.add_slide(blank)
        box = slide.shapes.add_textbox(Inches(0.6), Inches(0.4), Inches(12), Inches(6.6))
        tf = box.text_frame
        tf.word_wrap = True
        head = tf.paragraphs[0]
        head.text = f"{title}  第{i}页"
        head.font.size = PptPt(28)
        head.font.name = "Arial Unicode MS"
        for line in page.split("\n"):
            p = tf.add_paragraph()
            p.text = line
            p.font.size = PptPt(20)
            p.font.name = "Arial Unicode MS"
    prs.save(path)


def wrap_pixels(draw, text, font, max_w):
    lines = []
    for para in text.split("\n"):
        if para == "":
            lines.append("")
            continue
        line = ""
        for ch in para:
            trial = line + ch
            if draw.textlength(trial, font=font) > max_w and line:
                lines.append(line)
                line = ch
            else:
                line = trial
        lines.append(line)
    return lines


def write_png(path, text):
    font = ImageFont.truetype(FONT, 42)
    probe = ImageDraw.Draw(Image.new("RGB", (10, 10)))
    lines = wrap_pixels(probe, text, font, 1400)
    height = 80 + len(lines) * 64
    img = Image.new("RGB", (1600, max(height, 900)), "white")
    draw = ImageDraw.Draw(img)
    y = 40
    for line in lines:
        draw.text((48, y), line, fill="black", font=font)
        y += 64
    img.save(path, "PNG")


def main():
    if not os.path.exists(FONT):
        raise SystemExit(f"missing font {FONT}")
    OUT.mkdir(parents=True, exist_ok=True)
    rows = ["# guest 问答测试文档", "", "| 编号 | 类型 | 文件 | 问题 | 答案 |", "| --- | --- | --- | --- | --- |"]
    for n, fmt, title, question, answer, note in ITEMS:
        text = body(n, title, question, answer, note)
        name = f"qa-{n:02d}-{title}.{fmt if fmt != 'png' else 'png'}"
        path = OUT / name
        full_title = f"星河实验室{title}"
        if fmt == "md":
            write_md(path, f"# {full_title}\n\n" + text)
        elif fmt == "docx":
            write_docx(path, full_title, text)
        elif fmt == "pdf":
            write_pdf(path, full_title + "\n" + text)
        elif fmt == "pptx":
            write_pptx(path, full_title, text)
        elif fmt == "png":
            write_png(path, full_title + "\n" + text)
        else:
            raise SystemExit(fmt)
        rows.append(f"| QA-{n:02d} | {fmt} | `{name}` | {question} | {answer} |")
    manifest = Path(__file__).resolve().parent / "qa_manifest.md"
    manifest.write_text("\n".join(rows) + "\n", encoding="utf-8")
    print(f"wrote {len(ITEMS)} files to {OUT}")


if __name__ == "__main__":
    main()
