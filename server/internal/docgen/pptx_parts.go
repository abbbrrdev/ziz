package docgen

import "strconv"

// Static OOXML parts for the minimal pptx writer: slide master/layout/theme
// boilerplate every reader expects to find, even though our slides never
// use placeholder inheritance (every shape is drawn with absolute
// position/size, see pptx.go) — PowerPoint still refuses a deck missing
// these parts outright.

const (
	pptxSlideWidth  = 12192000 // 16:9 at the common 12192000x6858000 EMU size
	pptxSlideHeight = 6858000
	pptxAccent      = "1F5BFF"
	pptxDarkText    = "1F2937"
	pptxGrayText    = "6B7280"
)

const (
	relTypeSlideMaster = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster"
	relTypeSlideLayout = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout"
	relTypeSlide       = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide"
	relTypeTheme       = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme"
)

var pptxPresPropsXML = []byte(xmlHeader + `<p:presentationPr xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"/>`)
var pptxViewPropsXML = []byte(xmlHeader + `<p:viewPr xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"/>`)
var pptxTableStylesXML = []byte(xmlHeader + `<a:tblStyleLst xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" def="{5C22544A-7EE6-4342-B048-85BDC9FD1C3A}"/>`)

const blankSpTree = `<p:cSld><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>` +
	`<p:grpSpPr><a:xfrm xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>` +
	`</p:spTree></p:cSld>`

var pptxSlideMasterXML = []byte(xmlHeader + `<p:sldMaster xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">` +
	blankSpTree +
	`<p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>` +
	`<p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst>` +
	`</p:sldMaster>`)

var pptxSlideMasterRelsXML = relsXML([]relationship{
	{"rId1", relTypeSlideLayout, "../slideLayouts/slideLayout1.xml"},
	{"rId2", relTypeTheme, "../theme/theme1.xml"},
})

var pptxSlideLayoutXML = []byte(xmlHeader + `<p:sldLayout xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" type="blank" preserve="1">` +
	blankSpTree + `<p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`)

var pptxSlideLayoutRelsXML = relsXML([]relationship{
	{"rId1", relTypeSlideMaster, "../slideMasters/slideMaster1.xml"},
})

// pptxThemeXML is the standard Office theme skeleton (color/font/format
// schemes) with accent1 replaced by our one accent colour. PowerPoint will
// not reliably open a deck whose theme is missing any of these sections.
var pptxThemeXML = []byte(xmlHeader + `<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="Ziz">
<a:themeElements>
<a:clrScheme name="Ziz"><a:dk1><a:srgbClr val="1F2937"/></a:dk1><a:lt1><a:srgbClr val="FFFFFF"/></a:lt1>
<a:dk2><a:srgbClr val="44546A"/></a:dk2><a:lt2><a:srgbClr val="E7E9ED"/></a:lt2>
<a:accent1><a:srgbClr val="1F5BFF"/></a:accent1><a:accent2><a:srgbClr val="4472C4"/></a:accent2>
<a:accent3><a:srgbClr val="70AD47"/></a:accent3><a:accent4><a:srgbClr val="FFC000"/></a:accent4>
<a:accent5><a:srgbClr val="5B9BD5"/></a:accent5><a:accent6><a:srgbClr val="A5A5A5"/></a:accent6>
<a:hlink><a:srgbClr val="1F5BFF"/></a:hlink><a:folHlink><a:srgbClr val="954F72"/></a:folHlink></a:clrScheme>
<a:fontScheme name="Ziz"><a:majorFont><a:latin typeface="Calibri"/><a:ea typeface=""/><a:cs typeface=""/></a:majorFont>
<a:minorFont><a:latin typeface="Calibri"/><a:ea typeface=""/><a:cs typeface=""/></a:minorFont></a:fontScheme>
<a:fmtScheme name="Ziz">
<a:fillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill>
<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>
<a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:fillStyleLst>
<a:lnStyleLst><a:ln w="6350"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>
<a:ln w="12700"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>
<a:ln w="19050"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln></a:lnStyleLst>
<a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst>
<a:bgFillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill>
<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>
<a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:bgFillStyleLst>
</a:fmtScheme></a:themeElements></a:theme>`)

func pptxContentTypes(slideCount int, hasImages bool) []byte {
	overrides := []contentTypeOverride{
		{"/ppt/presentation.xml", "application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"},
		{"/ppt/slideMasters/slideMaster1.xml", "application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml"},
		{"/ppt/slideLayouts/slideLayout1.xml", "application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml"},
		{"/ppt/theme/theme1.xml", "application/vnd.openxmlformats-officedocument.theme+xml"},
		{"/ppt/presProps.xml", "application/vnd.openxmlformats-officedocument.presentationml.presProps+xml"},
		{"/ppt/viewProps.xml", "application/vnd.openxmlformats-officedocument.presentationml.viewProps+xml"},
		{"/ppt/tableStyles.xml", "application/vnd.openxmlformats-officedocument.presentationml.tableStyles+xml"},
		{"/docProps/core.xml", "application/vnd.openxmlformats-package.core-properties+xml"},
		{"/docProps/app.xml", "application/vnd.openxmlformats-officedocument.extended-properties+xml"},
	}
	for i := 1; i <= slideCount; i++ {
		overrides = append(overrides, contentTypeOverride{
			Part: "/ppt/slides/slide" + strconv.Itoa(i) + ".xml", ContentType: "application/vnd.openxmlformats-officedocument.presentationml.slide+xml",
		})
	}
	_ = hasImages // jpeg is already a Default extension in contentTypesXML
	return contentTypesXML(overrides)
}

func pptxDotRels() []byte {
	return relsXML([]relationship{
		{"rId1", relTypeOfficeDocument, "ppt/presentation.xml"},
		{"rId2", relTypeCoreProps, "docProps/core.xml"},
		{"rId3", relTypeExtendedProps, "docProps/app.xml"},
	})
}
