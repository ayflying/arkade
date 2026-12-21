import type { GlobalThemeOverrides } from 'naive-ui'

// Naive UI 会对主色做透明度计算，必须传入具体色值，不能传 var()。
// 两个主题共享控件尺寸，切换主题时表格行和编辑区不发生位移。
function consoleTheme(dark: boolean): GlobalThemeOverrides {
  const primary = dark ? '#83adff' : '#215ee9'
  const hover = dark ? '#a0c1ff' : '#194fcf'
  const body = dark ? '#101824' : '#f5f8fc'
  const surface = dark ? '#172231' : '#ffffff'
  const subtle = dark ? '#1c2a3c' : '#f5f8fc'
  const rule = dark ? '#2c3c51' : '#dce4ef'
  const ink = dark ? '#e6eef9' : '#17263d'
  const secondary = dark ? '#c0cde0' : '#394d67'
  const muted = dark ? '#9daec6' : '#586b84'
  return {
    common: {
      primaryColor: primary,
      primaryColorHover: hover,
      primaryColorPressed: dark ? '#6798ef' : '#153faa',
      primaryColorSuppl: hover,
      successColor: dark ? '#58d6aa' : '#067857',
      bodyColor: body,
      cardColor: surface,
      modalColor: surface,
      popoverColor: surface,
      tableColor: surface,
      textColor1: ink,
      textColor2: secondary,
      textColor3: muted,
      dividerColor: rule,
      borderColor: dark ? '#425570' : '#cbd6e5',
      borderRadius: '7px',
      fontFamily: '"Segoe UI", "PingFang SC", "Microsoft YaHei UI", system-ui, sans-serif',
      fontSize: '14px',
      heightMedium: '36px',
      heightSmall: '30px'
    },
    Button: { fontWeightStrong: '600', paddingMedium: '0 16px' },
    Form: { labelTextColor: ink, labelFontWeight: '500' },
    Card: { borderRadius: '10px', borderColor: rule, titleFontSizeMedium: '17px' },
    Dialog: { borderRadius: '12px' },
    DataTable: {
      thColor: subtle,
      thTextColor: secondary,
      thFontWeight: '600',
      thFontSizeMedium: '13px',
      thPaddingMedium: '11px 14px',
      tdPaddingMedium: '13px 14px',
      tdTextColor: ink,
      tdColorHover: dark ? '#22344c' : '#f0f5ff',
      borderColor: rule
    }
  }
}

export const themeOverrides = consoleTheme(false)
export const darkThemeOverrides = consoleTheme(true)
