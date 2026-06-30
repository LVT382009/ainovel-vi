#!/usr/bin/env python3
"""Translate CJK to Vietnamese in novel_context_test.go"""
import re
import sys

GLOSSARY = {
    # From task instructions
    "伏笔": "tiềm ẩn", "角色": "nhân vật", "状态": "trạng thái",
    "关系": "quan hệ", "章节": "chương", "卷": "tập",
    "弧": "chuỗi", "大纲": "đại cương", "摘要": "tóm tắt",
    "工具": "công cụ", "日志": "nhật ký", "优先级": "ưu tiên",
    "基础": "cơ bản", "完备": "đầy đủ", "缺少": "thiếu",
    "记录": "ghi", "返回": "trả về", "检查": "kiểm tra",
    "提交": "nộp", "模型": "model", "协调": "điều phối",
    "信号": "tín hiệu", "事件": "sự kiện", "配置": "cấu hình",
    "提示": "gợi ý", "审核": "xem xét", "述": "mô tả",
    "场景": "cảnh", "对话": "hội thoại", "结构": "cấu trúc",
    "数据": "dữ liệu", "文件": "tệp", "目录": "thư mục",
    "参数": "tham số", "错误": "lỗi", "完成": "hoàn thành",
    "必须": "phải", "默认": "mặc định", "匹配": "khớp",
    "删除": "xóa", "更新": "cập nhật", "创建": "tạo",
    "读取": "đọc", "写入": "ghi", "保存": "lưu",
    "发送": "gửi", "接收": "nhận", "启动": "khởi động",
    "停止": "dừng", "超时": "hết giờ", "重试": "thử lại",
    "并发": "đồng thời", "互斥": "độc quyền", "等待": "chờ",
    "安全": "an toàn", "权限": "quyền", "认证": "xác thực",
    "加密": "mã hóa", "漂移": "trôi dạt", "映射": "ánh xạ",
    "过滤": "lọc", "同步": "đồng bộ", "异步": "bất đồng bộ",
    "阻塞": "chặn", "迭代": "lặp lại", "并行": "song song",
    "被": "được", "将": "sẽ", "已": "đã", "未": "chưa",
    "不": "không", "从": "từ", "与": "với", "中": "trong",
    "后": "sau", "前": "trước", "终": "kết thúc",
    "故": "nên", "尽量": "tận mức", "混用": "hỗn dụng",

    # Extended: novel-domain terms found in the test file
    "题材": "đề tài", "基调": "sắc thái", "少年": "thiếu niên",
    "紧张": "căng thẳng", "压迫": "áp bức", "定位": "định vị",
    "流": "dòng", "主角": "nhân vật chính", "宗门": "tông môn",
    "活": "sống", "下来": "xuống", "内门": "nội môn",
    "终局": "kết thúc", "方向": "hướng", "真正": "thực sự",
    "执棋者": "người cầm quân", "写作": "viết", "禁区": "cấm zone",
    "提前": "trước", "揭露": "tiết lộ", "师尊": "sư tôn",
    "真相": "sự thật", "卖点": "điểm bán hàng", "弱者": "kẻ yếu",
    "逆袭": "nghịch tập", "每": "mỗi", "都要": "đều phải",
    "更高": "cao hơn", "换": "đổi", "危机": "khủng hoảng",
    "突破": "đột phá", "故事": "câu chuyện", "引擎": "động cơ",
    "试炼": "thử luyện", "争夺": "tranh giành", "身份": "thân phận",
    "推进": "thúc đẩy", "中段": "giữa chặng", "转折": "bước ngoặt",
    "被迫": "buộc phải", "转向": "chuyển sang", "另一条": "một tuyến khác",
    "修行": "tu hành", "路线": "tuyến", "入门": "nhập môn",
    "拜师": "bái sư", "立誓": "lập thệ", "长老": "trưởng lão",
    "暗中": "trong bí mật", "给出": "đưa ra", "邀请": "lời mời",
    "密谈": "mật đàm", "留下": "để lại", "令": "lệnh",
    "准备": "chuẩn bị", "回应": "hồi đáp", "整理": "sắp xếp",
    "线索": "đầu mối", "决定": "quyết định", "赴约": "đến hẹn",
    "谁": "ai", "背后": "sau lưng", "推动": "thúc đẩy",
    "这场": "lần này", "碑文": "bia văn", "残": "tàn",
    "外门": "ngoại môn", "弟子": "đệ tử", "旧债": "nợ cũ",
    "纠纷": "tranh chấp", "手中": "trong tay", "来历": "lai lịch",
    "山门": "sơn môn", "通道": "lối đi", "盘口": "bàn cược",
    "操盘人": "người điều khiển", "邀约": "lời mời",
    "夜": "đêm", "前夜": "đêm trước", "邀请真": "lời mời thật",
    "目": "mục", "规则": "quy tắc", "碑文残篇": "bia văn tàn tập",
    "盘": "bàn", "口": "miệng", "幕": "màn",

    # More terms from file
    "节奏": "nhịp độ", "拖沓": "kéo dài lê thê", "需要": "cần",
    "压缩": "nén", "前半": "nửa trước", "段": "đoạn",
    "过长": "quá dài", "迟迟": "mãi", "出现": "xuất hiện",
    "字": "chữ", "没有": "không có", "兑现": "thực hiện",
    "开场": "mở đầu", "摘要": "tóm tắt", "警告": "cảnh báo",
    "承诺": "cam kết", "错失": "bỏ lỡ", "约束": "ràng buộc",
    "规避": "né tránh", "承诺约束": "cam kết ràng buộc",
    "事件触发": "sự kiện kích hoạt", "支线": "nhánh phụ",
    "并发冲突": "xung đột đồng thời", "悬": "treo",
    "念": "niệm", "者是": "giả là", "一名": "một",
    "少年名": "thiếu niên tên", "zien": "ziyan",

    # Domain: novel outline/story structure
    "前提": "tiền đề", "语气": "giọng điệu", "升级": "nâng cấp",
    "成长": "trưởng thành", "矛盾": "mâu thuẫn", "目标": "mục tiêu",
    "承诺": "cam kết", "每": "mỗi", "场": "trận",
    "遏制": "kiềm chế", "权力": "quyền lực", "改革": "cải cách",
    "编年体": "biên niên", "伪纪实": "ngụy ký sự",
    "地标": "địa tiêu", "世界观": "thế giới quan",
    "设定": "thiết lập", "体系": "hệ thống", "背景": "bối cảnh",
    "地理": "địa lý", "政治": "chính trị", "宗教": "tôn giáo",
    "文化": "văn hóa", "经济": "kinh tế", "种族": "chủng tộc",
    "物理法则": "quy luật vật lý", "魔法体系": "hệ thống ma thuật",
    "社会结构": "cấu trúc xã hội", "纪年": "kỷ nguyên",
    "格局": "cục diện", "势力": "thế lực", "范畴": "phạm trù",

    # More specific terms
    "并": "và", "和": "và", "的": "của", "了": "đã",
    "在": "trong", "是": "là", "有": "có", "这": "này",
    "那": "đó", "他": "anh ấy", "她": "cô ấy", "它": "nó",
    "们": "chúng", "会": "sẽ", "能": "có thể", "要": "muốn",
    "可以": "có thể", "应该": "nên", "或者": "hoặc",
    "因为": "bởi vì", "所以": "vì vậy", "但是": "nhưng",
    "如果": "nếu", "就": "thì", "也": "cũng", "还": "vẫn",
    "都": "đều", "只": "chỉ", "很": "rất", "最": "nhất",
    "第一": "thứ nhất", "着": "đang", "过": "qua",
    "来": "đến", "去": "đi", "到": "đến", "里": "trong",
    "时": "lúc", "时候": "khi", "后": "sau",
    "里": "trong", "上": "trên", "下面": "dưới",
    "出": "ra", "起": "bắt đầu", "让": "để",
    "被": "được", "把": "lấy", "给": "cho",
    "对": "đúng", "好": "tốt", "坏": "xấu",
    "大": "lớn", "小": "nhỏ", "多": "nhiều",
    "少": "ít", "新": "mới", "旧": "cũ",
    "头": "đầu", "尾": "đuôi", "开始": "bắt đầu",

    # Novel-specific terms continued
    "线": "tuyến", "协议": "thỏa thuận", "标记": "đánh dấu",
    "段": "đoạn", "区间": "khoảng", "简历": "lý lịch",
    "概念": "khái niệm", "理由": "lý do", "经典": "kinh điển",
    "评": "đánh giá", "确": "chắc chắn", "确凿": "chắc chắn",
    "引子": "mở đầu", "包含": "bao gồm", "说明": "giải thích",
    "注": "chú", "意": "ý", "注意": "chú ý",
    "至": "đến", "止": "dừng", "之间": "giữa",
    "同": "cùng", "及": "và", "签": "ký",
    "条": "điều", "款": "khoản", "背": "lưng",
    "后": "sau", "手": "tay", "中": "trong",
    "的": "của", "产": "sản", "生": "sinh",
    "约": "hẹn", "赴": "đi", "整": "trọn",
    "决": "quyết", "则": "thì", "依": " Theo",
    "据": "căn cứ", "真": "thật", "目": "mục tiêu",
    "题": "đề", "暗": "bí mật", "密": "mật",
    "谈": "nói", "留": "để lại", "下": "xuống",
    "誓": "thề", "外": "ngoại", "旧": "cũ",
    "纠": "tranh chấp phần", "纷": "tranh chấp",
    "来": "lai", "历": "lịch sử",
    "隐": "ẩn", "藏": "giấu", "通": "thông",
    "道": "đạo/lối", "盘": "bàn", "口": "cửa",
    "操": "điều khiển", "碑": "bia", "文": "văn",
    "残": "tàn", "篇": "phần", "残篇": "tàn tập",

    # Punctuation
    "。": ".", "：": ":", "、": ",", "（）": "()",
    "【】": "[]", "《》": "",
    "，": ",", "；": ";", "？": "?", "！": "!",

    # Additional from context
    "提供": "cung cấp", "是否": "có hay không",
    "如": "như", "无": "không", "其": "của nó",
    "相应": "tương ứng", "等等": "vân vân",
    "若": "nếu", "则": "thì", "只": "chỉ",
    "需": "cần", "当": "khi", "该": "đó",
    "本": "bản", "自": "từ", "身": "bản thân",
    "些": "một số", "之": "của", "所": "nơi",
    "件": "vật/sự", "此时": "lúc này",
    "种": "loại", "类": "hạng", "部分": "phần",
    "被": "bị", "把": "đem", "使": "làm cho",
    "发": "phát", "动": "động", "行": "hành",
    "言": "lời", "语": "ngôn ngữ", "文字": "văn tự",
    "章": "chương", "节": "tiết", "篇": "bài",
    "集": "tập", "期": "kỳ", "页": "trang",
    "行": "dòng", "列": "cột", "组": "nhóm",
    "成": "thành", "为": "là", "于": "ở",
    "即": "tức", "却": "nhưng", "而": "mà",
    "能": "có thể", "可": "có thể", "所": "cái đó",

    # Novel writing terms
    "大纲": "đại cương", "扩展": "mở rộng",
    "合约": "hợp đồng", "收敛": "thu hẹp",
    "贵": "quý", "剑": "kiếm", "世": "thế",
    " któr": "khi", "俩": "cả hai",
    "任": "nhậm", "份": "phần", "位": "vị trí",
    "例": "ví dụ", "信": "tin", "修": "tu sửa",
    "偏": "thiên về", "先": "trước", "克": "khắc",
    "准": "chuẩn", "凡": "thường", "冷": "lạnh",
    "剩": "còn lại", "加": "thêm", "势": "thế",
    "区": "khu vực", "医": "y", "单": "đơn",
    "南": "nam", "印": "ấn", "危": "nguy hiểm",
    "历": "lịch sử", "压": "áp", "参": "tham gia",
    "变": "biến", "古": "cổ", "召": "triệu tập",
    "合": "hợp", "否": "không", "启": "mở",
    "命": "mệnh", "回": "trở về", "四": "bốn",
    "地": "đất", "场": "sự kiện", "互": "lẫn nhau",
    "且": "và", "世": "thế giới", "两": "hai",

    # More specific from the file
    "天乾": "Thiên Càn", "大陆": "đại lục", "宗门": "tông môn",
    "结构": "cấu trúc", "关键": "then chốt", "信息": "thông tin",
    "契约": "hợp đồng cam kết", "剑尊": "kiếm tôn",
    "遗迹": "di tích", "贪狼": "tham lang",
    "维持": "duy trì", "平衡": "cân bằng",
    "乙": "ất", "丙": "bính",
}

# Multi-char terms first (longest match first), then single-char
sorted_keys = sorted(GLOSSARY.keys(), key=lambda x: (-len(x), x))

def translate_line(line):
    """Translate CJK in a single line, preserving code structure."""
    result = line
    for cjk in sorted_keys:
        if cjk in result:
            result = result.replace(cjk, GLOSSARY[cjk])
    return result

with open('novel_context_test.go', 'r', encoding='utf-8') as f:
    lines = f.readlines()

translated = []
changes = 0
for i, line in enumerate(lines):
    new_line = translate_line(line)
    if new_line != line:
        changes += 1
    translated.append(new_line)

with open('novel_context_test.go', 'w', encoding='utf-8', newline='\n') as f:
    f.writelines(translated)

print(f"Changed {changes} lines")

# Check remaining CJK
remaining = 0
for i, line in enumerate(translated, 1):
    if re.search(r'[一-鿿㐀-䶿豈-﫿]', line):
        remaining += 1

if remaining > 0:
    print(f"WARNING: {remaining} lines still have CJK")
    # Show first few remaining
    for i, line in enumerate(translated, 1):
        chars = re.findall(r'[一-鿿㐀-䶿豈-﫿]', line)
        if chars:
            print(f"  L{i}: {''.join(chars[:20])}")
            if i > 180:
                break
else:
    print("All CJK translated!")
