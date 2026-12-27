Add-Type -AssemblyName PresentationFramework
Add-Type -AssemblyName PresentationCore
Add-Type -AssemblyName WindowsBase

# Enable Windows 10/11 dark titlebar when AppsUseLightTheme == 0
Add-Type @"
using System;
using System.Runtime.InteropServices;
public static class WfDwm {
    [DllImport("dwmapi.dll")]
    public static extern int DwmSetWindowAttribute(IntPtr hwnd, int attr, ref int attrValue, int attrSize);
}
"@ -ErrorAction SilentlyContinue

$jsonPath = $env:WF_POPUP_JSON
if (-not $jsonPath -or -not (Test-Path $jsonPath)) { exit 1 }
$data = Get-Content -Path $jsonPath -Raw -Encoding UTF8 | ConvertFrom-Json

$isLight = $false
try {
    $reg = Get-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize' -Name 'AppsUseLightTheme' -ErrorAction Stop
    $isLight = ($reg.AppsUseLightTheme -eq 1)
} catch {}

if ($isLight) {
    $bg         = '#F7F8FA'
    $surface    = '#FFFFFF'
    $surfaceAlt = '#F1F5F9'
    $border     = '#E2E8F0'
    $text       = '#0F172A'
    $muted      = '#64748B'
    $accent     = '#2563EB'
    $accentText = '#FFFFFF'
    $cautionBg  = '#FEF3C7'
    $cautionFg  = '#B45309'
    $infoBg     = '#E0F2FE'
    $infoFg     = '#0369A1'
    $btnHover   = '#E2E8F0'
} else {
    $bg         = '#18181B'
    $surface    = '#222227'
    $surfaceAlt = '#2A2A31'
    $border     = '#34343D'
    $text       = '#F4F4F5'
    $muted      = '#A1A1AA'
    $accent     = '#60A5FA'
    $accentText = '#0F172A'
    $cautionBg  = '#3A2B12'
    $cautionFg  = '#FBBF24'
    $infoBg     = '#122A3A'
    $infoFg     = '#38BDF8'
    $btnHover   = '#34343D'
}

[xml]$xaml = @"
<Window xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation"
        xmlns:x="http://schemas.microsoft.com/winfx/2006/xaml"
        Title="wherefrom"
        Width="480"
        SizeToContent="Height"
        ResizeMode="NoResize"
        WindowStartupLocation="CenterScreen"
        Background="$bg"
        Foreground="$text"
        FontFamily="Segoe UI"
        FontSize="13">
  <Window.Resources>
    <Style TargetType="Button" x:Key="SecondaryBtn">
      <Setter Property="Background" Value="$surfaceAlt"/>
      <Setter Property="Foreground" Value="$text"/>
      <Setter Property="BorderBrush" Value="$border"/>
      <Setter Property="BorderThickness" Value="1"/>
      <Setter Property="Padding" Value="12,6"/>
      <Setter Property="FontSize" Value="12"/>
      <Setter Property="Cursor" Value="Hand"/>
      <Setter Property="Template">
        <Setter.Value>
          <ControlTemplate TargetType="Button">
            <Border x:Name="b" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}"
                    BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="6" Padding="{TemplateBinding Padding}">
              <ContentPresenter HorizontalAlignment="Center" VerticalAlignment="Center"/>
            </Border>
            <ControlTemplate.Triggers>
              <Trigger Property="IsMouseOver" Value="True">
                <Setter TargetName="b" Property="Background" Value="$btnHover"/>
              </Trigger>
              <Trigger Property="IsEnabled" Value="False">
                <Setter Property="Opacity" Value="0.45"/>
              </Trigger>
            </ControlTemplate.Triggers>
          </ControlTemplate>
        </Setter.Value>
      </Setter>
    </Style>
    <Style TargetType="Button" x:Key="PrimaryBtn" BasedOn="{StaticResource SecondaryBtn}">
      <Setter Property="Background" Value="$accent"/>
      <Setter Property="Foreground" Value="$accentText"/>
      <Setter Property="BorderBrush" Value="$accent"/>
      <Setter Property="FontWeight" Value="SemiBold"/>
      <Setter Property="Template">
        <Setter.Value>
          <ControlTemplate TargetType="Button">
            <Border x:Name="b" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}"
                    BorderThickness="0" CornerRadius="6" Padding="{TemplateBinding Padding}">
              <ContentPresenter HorizontalAlignment="Center" VerticalAlignment="Center"/>
            </Border>
            <ControlTemplate.Triggers>
              <Trigger Property="IsMouseOver" Value="True">
                <Setter TargetName="b" Property="Opacity" Value="0.9"/>
              </Trigger>
            </ControlTemplate.Triggers>
          </ControlTemplate>
        </Setter.Value>
      </Setter>
    </Style>
    <Style TargetType="Button" x:Key="LinkBtn">
      <Setter Property="Background" Value="Transparent"/>
      <Setter Property="Foreground" Value="$muted"/>
      <Setter Property="BorderThickness" Value="0"/>
      <Setter Property="Padding" Value="0,4"/>
      <Setter Property="FontSize" Value="12"/>
      <Setter Property="Cursor" Value="Hand"/>
      <Setter Property="HorizontalContentAlignment" Value="Left"/>
      <Setter Property="Template">
        <Setter.Value>
          <ControlTemplate TargetType="Button">
            <ContentPresenter HorizontalAlignment="Left" VerticalAlignment="Center"/>
          </ControlTemplate>
        </Setter.Value>
      </Setter>
      <Style.Triggers>
        <Trigger Property="IsMouseOver" Value="True">
          <Setter Property="Foreground" Value="$text"/>
        </Trigger>
      </Style.Triggers>
    </Style>
    <Style TargetType="TextBox" x:Key="MonoBox">
      <Setter Property="Background" Value="$bg"/>
      <Setter Property="Foreground" Value="$text"/>
      <Setter Property="BorderBrush" Value="$border"/>
      <Setter Property="BorderThickness" Value="1"/>
      <Setter Property="Padding" Value="7,5"/>
      <Setter Property="FontFamily" Value="Consolas, Courier New"/>
      <Setter Property="FontSize" Value="11.5"/>
      <Setter Property="IsReadOnly" Value="True"/>
      <Setter Property="TextWrapping" Value="Wrap"/>
    </Style>
  </Window.Resources>

  <StackPanel Margin="20,18,20,18">
    <!-- Header -->
    <Grid Margin="0,0,0,14">
      <Grid.ColumnDefinitions>
        <ColumnDefinition Width="Auto"/>
        <ColumnDefinition Width="*"/>
      </Grid.ColumnDefinitions>
      <Image x:Name="LogoImg" Width="40" Height="40" Margin="0,0,12,0" VerticalAlignment="Center" RenderOptions.BitmapScalingMode="HighQuality"/>
      <StackPanel Grid.Column="1" VerticalAlignment="Center">
        <TextBlock x:Name="FilenameText" FontSize="15" FontWeight="SemiBold" TextTrimming="CharacterEllipsis"/>
        <TextBlock x:Name="SubHeaderText" FontSize="12" Foreground="$muted" Margin="0,2,0,0"/>
      </StackPanel>
    </Grid>

    <!-- Summary Card -->
    <Border Background="$surface" BorderBrush="$border" BorderThickness="1" CornerRadius="8" Padding="14,12">
      <StackPanel>
        <Grid Margin="0,0,0,6">
          <Grid.ColumnDefinitions>
            <ColumnDefinition Width="92"/>
            <ColumnDefinition Width="*"/>
          </Grid.ColumnDefinitions>
          <TextBlock Text="From" Foreground="$muted" FontSize="12" VerticalAlignment="Center"/>
          <TextBlock x:Name="FromText" Grid.Column="1" FontWeight="SemiBold" FontSize="13" Foreground="$accent" TextTrimming="CharacterEllipsis"/>
        </Grid>
        <Grid x:Name="TitleRow" Margin="0,0,0,6" Visibility="Collapsed">
          <Grid.ColumnDefinitions>
            <ColumnDefinition Width="92"/>
            <ColumnDefinition Width="*"/>
          </Grid.ColumnDefinitions>
          <TextBlock Text="Page" Foreground="$muted" FontSize="12"/>
          <TextBlock x:Name="PageTitleShort" Grid.Column="1" FontSize="12" TextTrimming="CharacterEllipsis"/>
        </Grid>
        <Grid x:Name="AppRow" Margin="0,0,0,6">
          <Grid.ColumnDefinitions>
            <ColumnDefinition Width="92"/>
            <ColumnDefinition Width="*"/>
          </Grid.ColumnDefinitions>
          <TextBlock Text="App" Foreground="$muted" FontSize="12"/>
          <TextBlock x:Name="AppText" Grid.Column="1" FontSize="12"/>
        </Grid>
        <Grid x:Name="DateRow">
          <Grid.ColumnDefinitions>
            <ColumnDefinition Width="92"/>
            <ColumnDefinition Width="*"/>
          </Grid.ColumnDefinitions>
          <TextBlock Text="Downloaded" Foreground="$muted" FontSize="12"/>
          <TextBlock x:Name="DateText" Grid.Column="1" FontSize="12"/>
        </Grid>
        <Border x:Name="SafetyBanner" Visibility="Collapsed" CornerRadius="6" Padding="8,5" Margin="0,10,0,0">
          <TextBlock x:Name="SafetyText" FontSize="11.5" TextWrapping="Wrap"/>
        </Border>
        <Border x:Name="NotePreview" Visibility="Collapsed" Background="$surfaceAlt" CornerRadius="6" Padding="8,5" Margin="0,10,0,0">
          <TextBlock x:Name="NotePreviewText" FontSize="12" TextWrapping="Wrap"/>
        </Border>
      </StackPanel>
    </Border>

    <!-- Expander Toggle -->
    <Button x:Name="ToggleBtn" Style="{StaticResource LinkBtn}" Margin="2,10,0,2" Content="&#9656;  Expand details"/>

    <!-- Expandable Details Section -->
    <Border x:Name="DetailsPanel" Visibility="Collapsed" Background="$surface" BorderBrush="$border" BorderThickness="1" CornerRadius="8" Padding="14,12" Margin="0,4,0,0">
      <StackPanel>
        <StackPanel x:Name="UrlBlock" Margin="0,0,0,9">
          <TextBlock Text="Source URL (scrubbed)" Foreground="$muted" FontSize="11" Margin="0,0,0,3"/>
          <TextBox x:Name="UrlBox" Style="{StaticResource MonoBox}" MaxHeight="68" VerticalScrollBarVisibility="Auto"/>
        </StackPanel>
        <StackPanel x:Name="RefBlock" Visibility="Collapsed" Margin="0,0,0,9">
          <TextBlock Text="Referrer URL" Foreground="$muted" FontSize="11" Margin="0,0,0,3"/>
          <TextBox x:Name="RefBox" Style="{StaticResource MonoBox}" MaxHeight="52" VerticalScrollBarVisibility="Auto"/>
        </StackPanel>
        <StackPanel Margin="0,0,0,9">
          <TextBlock Text="Detection" Foreground="$muted" FontSize="11" Margin="0,0,0,2"/>
          <TextBlock x:Name="LayersText" FontFamily="Consolas, Courier New" FontSize="11.5" TextWrapping="Wrap"/>
        </StackPanel>
        <StackPanel Margin="0,0,0,10">
          <Grid Margin="0,0,0,3">
            <Grid.ColumnDefinitions>
              <ColumnDefinition Width="*"/>
              <ColumnDefinition Width="Auto"/>
            </Grid.ColumnDefinitions>
            <TextBlock Text="File path" Foreground="$muted" FontSize="11" VerticalAlignment="Center"/>
            <Button x:Name="CopyPathBtn" Grid.Column="1" Style="{StaticResource LinkBtn}" Content="Copy path" FontSize="11" Padding="4,0"/>
          </Grid>
          <TextBox x:Name="PathBox" Style="{StaticResource MonoBox}"/>
        </StackPanel>
        <StackPanel>
          <TextBlock Text="Why did you save this? (press Enter to save)" Foreground="$muted" FontSize="11" Margin="0,0,0,3"/>
          <Grid>
            <Grid.ColumnDefinitions>
              <ColumnDefinition Width="*"/>
              <ColumnDefinition Width="Auto"/>
            </Grid.ColumnDefinitions>
            <TextBox x:Name="NoteInput" Background="$bg" Foreground="$text" BorderBrush="$border" BorderThickness="1" Padding="7,5" FontSize="12"/>
            <Button x:Name="SaveNoteBtn" Grid.Column="1" Style="{StaticResource SecondaryBtn}" Content="Save" Margin="8,0,0,0" Padding="12,5"/>
          </Grid>
        </StackPanel>
      </StackPanel>
    </Border>

    <!-- Action Bar -->
    <Grid Margin="0,14,0,0">
      <Grid.ColumnDefinitions>
        <ColumnDefinition Width="Auto"/>
        <ColumnDefinition Width="Auto"/>
        <ColumnDefinition Width="*"/>
        <ColumnDefinition Width="Auto"/>
      </Grid.ColumnDefinitions>
      <Button x:Name="CopyBtn" Style="{StaticResource SecondaryBtn}" Content="Copy URL" Margin="0,0,8,0"/>
      <Button x:Name="OpenBtn" Grid.Column="1" Style="{StaticResource SecondaryBtn}" Content="Open source"/>
      <Button x:Name="CloseBtn" Grid.Column="3" Style="{StaticResource PrimaryBtn}" Content="Close" IsDefault="True" IsCancel="True" MinWidth="78"/>
    </Grid>
  </StackPanel>
</Window>
"@

$reader = New-Object System.Xml.XmlNodeReader $xaml
$win = [Windows.Markup.XamlReader]::Load($reader)

if (-not $isLight) {
    $win.Add_SourceInitialized({
        try {
            $hwnd = (New-Object System.Windows.Interop.WindowInteropHelper($win)).Handle
            $val = 1
            [void][WfDwm]::DwmSetWindowAttribute($hwnd, 20, [ref]$val, 4)
        } catch {}
    })
}

# Set window icon and header logo
if ($data.icon_path -and (Test-Path $data.icon_path)) {
    try {
        $win.Icon = [Windows.Media.Imaging.BitmapFrame]::Create([Uri]::new($data.icon_path))
    } catch {}
}
$logoImg = $win.FindName("LogoImg")
if ($data.logo_path -and (Test-Path $data.logo_path)) {
    try {
        $bmp = New-Object System.Windows.Media.Imaging.BitmapImage
        $bmp.BeginInit()
        $bmp.UriSource = [Uri]::new($data.logo_path)
        $bmp.CacheOption = [System.Windows.Media.Imaging.BitmapCacheOption]::OnLoad
        $bmp.EndInit()
        $logoImg.Source = $bmp
    } catch {}
}

$win.Title = "wherefrom — $($data.filename)"
$win.FindName("FilenameText").Text = $data.filename
$win.FindName("FilenameText").ToolTip = $data.file_path
$win.FindName("SubHeaderText").Text = "$($data.file_size)  ·  Local provenance"

$fromLabel = $data.domain
if ($data.service_label -and $data.service_label -ne $data.domain) {
    $fromLabel = "$($data.domain) ($($data.service_label))"
}
$fromEl = $win.FindName("FromText")
$fromEl.Text = $fromLabel
if (-not $data.has_origin) {
    $fromEl.Foreground = [Windows.Media.BrushConverter]::new().ConvertFromString($muted)
}

if ($data.page_title) {
    $win.FindName("TitleRow").Visibility = "Visible"
    $win.FindName("PageTitleShort").Text = $data.page_title
    $win.FindName("PageTitleShort").ToolTip = $data.page_title
}
if ($data.has_origin) {
    $win.FindName("AppText").Text = "$($data.app)  ·  $($data.confidence)"
    $win.FindName("DateText").Text = "$($data.downloaded)  ($($data.downloaded_at))"
} else {
    $win.FindName("AppRow").Visibility = "Collapsed"
    $win.FindName("DateRow").Visibility = "Collapsed"
}

if ($data.safety_level -eq "caution") {
    $sb = $win.FindName("SafetyBanner")
    $sb.Visibility = "Visible"
    $sb.Background = [Windows.Media.BrushConverter]::new().ConvertFromString($cautionBg)
    $st = $win.FindName("SafetyText")
    $st.Foreground = [Windows.Media.BrushConverter]::new().ConvertFromString($cautionFg)
    $st.Text = [char]0x26A0 + "  " + $data.safety_reason
} elseif ($data.safety_level -eq "info") {
    $sb = $win.FindName("SafetyBanner")
    $sb.Visibility = "Visible"
    $sb.Background = [Windows.Media.BrushConverter]::new().ConvertFromString($infoBg)
    $st = $win.FindName("SafetyText")
    $st.Foreground = [Windows.Media.BrushConverter]::new().ConvertFromString($infoFg)
    $st.Text = $data.safety_reason
}

$notePreview = $win.FindName("NotePreview")
$notePreviewText = $win.FindName("NotePreviewText")
$noteInput = $win.FindName("NoteInput")
if ($data.note) {
    $notePreview.Visibility = "Visible"
    $notePreviewText.Text = "Note: $($data.note)"
    $noteInput.Text = $data.note
}

if ($data.host_url) {
    $win.FindName("UrlBox").Text = $data.host_url
} else {
    $win.FindName("UrlBlock").Visibility = "Collapsed"
}
if ($data.referrer_url) {
    $win.FindName("RefBlock").Visibility = "Visible"
    $win.FindName("RefBox").Text = $data.referrer_url
}
$win.FindName("LayersText").Text = $data.layers
$win.FindName("PathBox").Text = $data.file_path

# Helper to briefly flash button text then restore it
function Reset-ButtonLater {
    param($Button, [string]$Label, [int]$Ms = 1500)
    $t = New-Object System.Windows.Threading.DispatcherTimer
    $t.Interval = [TimeSpan]::FromMilliseconds($Ms)
    $t.Add_Tick({
        param($s, $e)
        $s.Stop()
        $Button.Content = $Label
    })
    $t.Start()
}

# Expand/collapse details toggle (also triggered via Ctrl+D)
$toggleBtn = $win.FindName("ToggleBtn")
$detailsPanel = $win.FindName("DetailsPanel")
$script:expanded = $false
$toggleDetails = {
    $script:expanded = -not $script:expanded
    if ($script:expanded) {
        $detailsPanel.Visibility = "Visible"
        $toggleBtn.Content = [char]0x25BE + "  Hide details"
    } else {
        $detailsPanel.Visibility = "Collapsed"
        $toggleBtn.Content = [char]0x25B8 + "  Expand details"
    }
}
$toggleBtn.Add_Click($toggleDetails)

$win.Add_PreviewKeyDown({
    param($s, $e)
    if ($e.Key -eq [System.Windows.Input.Key]::D -and
        ([System.Windows.Input.Keyboard]::Modifiers -band [System.Windows.Input.ModifierKeys]::Control)) {
        $e.Handled = $true
        & $toggleDetails
    }
})

# Copy path
$copyPathBtn = $win.FindName("CopyPathBtn")
$copyPathBtn.Add_Click({
    try {
        [System.Windows.Clipboard]::SetText($data.file_path)
        $copyPathBtn.Content = "Copied!"
        Reset-ButtonLater -Button $copyPathBtn -Label "Copy path"
    } catch {}
})

# Copy URL
$copyBtn = $win.FindName("CopyBtn")
$urlToCopy = if ($data.host_url) { $data.host_url } elseif ($data.open_url) { $data.open_url } else { "" }
if (-not $urlToCopy) {
    $copyBtn.IsEnabled = $false
} else {
    $copyBtn.Add_Click({
        try {
            [System.Windows.Clipboard]::SetText($urlToCopy)
            $copyBtn.Content = "Copied!"
            Reset-ButtonLater -Button $copyBtn -Label "Copy URL"
        } catch {}
    })
}

# Open source page
$openBtn = $win.FindName("OpenBtn")
if (-not $data.open_url) {
    $openBtn.IsEnabled = $false
} else {
    $openBtn.Add_Click({
        try { Start-Process $data.open_url } catch {}
    })
}

# Save note (click OR Enter inside NoteInput)
$saveNoteBtn = $win.FindName("SaveNoteBtn")
$saveNoteAction = {
    $text = $noteInput.Text.Trim()
    if (-not $data.exe_path -or -not (Test-Path $data.exe_path)) { return }
    try {
        $pinfo = New-Object System.Diagnostics.ProcessStartInfo
        $pinfo.FileName = $data.exe_path
        $pinfo.CreateNoWindow = $true
        $pinfo.UseShellExecute = $false
        $quoteArg = {
            param([string]$s)
            # Escape embedded quotes and trailing backslashes for CommandLineToArgvW.
            $e = $s -replace '(\\*)"', '$1$1\"'
            $e = $e -replace '(\\+)$', '$1$1'
            return "`"$e`""
        }
        $pinfo.Arguments = "note " + (& $quoteArg $data.file_path) + " " + (& $quoteArg $text)
        $proc = [System.Diagnostics.Process]::Start($pinfo)
        $proc.WaitForExit(5000) | Out-Null
        if ($text) {
            $notePreview.Visibility = "Visible"
            $notePreviewText.Text = "Note: $text"
        } else {
            $notePreview.Visibility = "Collapsed"
        }
        $saveNoteBtn.Content = "Saved!"
        Reset-ButtonLater -Button $saveNoteBtn -Label "Save"
    } catch {}
}
$saveNoteBtn.Add_Click($saveNoteAction)
$noteInput.Add_KeyDown({
    param($s, $e)
    if ($e.Key -eq [System.Windows.Input.Key]::Enter) {
        # Prevent Enter from triggering CloseBtn (IsDefault) while saving a note.
        $e.Handled = $true
        & $saveNoteAction
    }
})

$win.FindName("CloseBtn").Add_Click({ $win.Close() })
[void]$win.ShowDialog()
